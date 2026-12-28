package flowztkkeygroupmem

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

type reduceTask[K comparable, V any] struct {
	task.Base
	in             flowz.Pipe[flowztkkey.KV[K, V]]
	reduceFn       func(V, V) V
	batchSize      int
	maxConcurrency flowz.Concurrency
	outWriter      flowz.PipeWriter[flowztkkey.KV[K, V]]
	outPipe        flowz.Pipe[flowztkkey.KV[K, V]]
	mu             sync.Mutex
	global         map[K]V
}

// Reduce aggregates values by key in memory using an associative reduceFn and returns a runnable Task and output Pipe.
func Reduce[K comparable, V any](in flowz.Pipe[flowztkkey.KV[K, V]], opts Options, reduceFn func(V, V) V) (task.Task, flowz.Pipe[flowztkkey.KV[K, V]]) {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}
	minBytes := opts.BufferMinBytes
	if minBytes <= 0 {
		minBytes = 64 * 1024
	}
	maxBytes := opts.BufferMaxBytes
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024
	}

	pw := flowz.NewPipe[flowztkkey.KV[K, V]](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	t := &reduceTask[K, V]{
		in:             in,
		reduceFn:       reduceFn,
		batchSize:      batchSize,
		maxConcurrency: opts.MaxConcurrency,
		outWriter:      pw,
		outPipe:        pw.GetPipe(),
		global:         make(map[K]V),
	}

	return t, pw.GetPipe()
}

func (t *reduceTask[K, V]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.in == nil || t.outWriter.IsFull() {
		return 0
	}

	active := t.ActiveRoutines()
	ready := t.in.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := t.in.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1 // Claim EOF
		}
		return 0
	}
	target := t.maxConcurrency.Get(1, ready)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *reduceTask[K, V]) RunOne(ctx context.Context) error {
	if t.in == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[flowztkkey.KV[K, V]]
	n, err := t.in.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("flowztkkeygroupmem reduce read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	localMap := make(map[K]V)
	buf := make([]flowztkkey.KV[K, V], 256)

	for {
		nr, rErr := split.Read(ctx, buf, len(buf))
		for i := 0; i < nr; i++ {
			kv := buf[i]
			if existing, ok := localMap[kv.Key]; ok {
				localMap[kv.Key] = t.reduceFn(existing, kv.Value)
			} else {
				localMap[kv.Key] = kv.Value
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("flowztkkeygroupmem reduce read split elements: %w", rErr)
		}
	}

	if len(localMap) > 0 {
		t.mergeGlobal(localMap)
	}

	return err
}

func (t *reduceTask[K, V]) mergeGlobal(localMap map[K]V) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for k, v := range localMap {
		if existing, ok := t.global[k]; ok {
			t.global[k] = t.reduceFn(existing, v)
		} else {
			t.global[k] = v
		}
	}
}

func (t *reduceTask[K, V]) snapshotGlobal() []flowztkkey.KV[K, V] {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := make([]flowztkkey.KV[K, V], 0, len(t.global))
	for k, v := range t.global {
		items = append(items, flowztkkey.KV[K, V]{Key: k, Value: v})
	}
	return items
}

func (t *reduceTask[K, V]) globalCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.global)
}

func (t *reduceTask[K, V]) RunFinalize(ctx context.Context) error {
	items := t.snapshotGlobal()

	for cursor := 0; cursor < len(items); cursor += t.batchSize {
		end := cursor + t.batchSize
		if end > len(items) {
			end = len(items)
		}
		batch := items[cursor:end]
		sp := flowz.NewSliceSplit(batch, true)
		if _, err := t.outWriter.SendSplits(ctx, []flowz.Split[flowztkkey.KV[K, V]]{sp}); err != nil {
			return fmt.Errorf("flowztkkeygroupmem reduce send splits: %w", err)
		}
	}

	if err := t.outWriter.Close(); err != nil {
		return fmt.Errorf("flowztkkeygroupmem reduce close writer: %w", err)
	}
	return nil
}

func (t *reduceTask[K, V]) StageSnapshot() metric.StageSnapshot {
	snap := t.outPipe.GetMetrics()
	snap.ElementsOut = int64(t.globalCount())
	return metric.NewStageSnapshot("key_reduce_mem", snap)
}
