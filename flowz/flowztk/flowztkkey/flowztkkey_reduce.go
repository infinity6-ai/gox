package flowztkkey

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

// ReduceOptions configures the keyed reduction stage.
type ReduceOptions struct {
	// BatchSize specifies the maximum elements packed into a single emitted split. Defaults to 100 if <= 0.
	BatchSize int

	// MaxConcurrency specifies maximum worker routines for parallel split processing.
	// A value <= 0 represents unconstrained concurrency (scaling up to available scheduler routines).
	MaxConcurrency flowz.Concurrency

	// BufferMinBytes sets the minimum memory ceiling for the output buffer. Defaults to 64KB if <= 0.
	BufferMinBytes int64

	// BufferMaxBytes sets the maximum memory ceiling for the output buffer. Defaults to 10MB if <= 0.
	BufferMaxBytes int64
}

type reduceByKeyTask[K comparable, V any] struct {
	task.Base
	in             flowz.Pipe[KV[K, V]]
	reduceFn       func(V, V) V
	batchSize      int
	maxConcurrency flowz.Concurrency
	outWriter      flowz.PipeWriter[KV[K, V]]
	outPipe        flowz.Pipe[KV[K, V]]
	mu             sync.Mutex
	global         map[K]V
}

// ReduceByKey aggregates values by key using an associative reduceFn and returns a runnable Task and output Pipe.
func ReduceByKey[K comparable, V any](in flowz.Pipe[KV[K, V]], opts ReduceOptions, reduceFn func(V, V) V) (task.Task, flowz.Pipe[KV[K, V]]) {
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

	pw := flowz.NewPipe[KV[K, V]](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	t := &reduceByKeyTask[K, V]{
		in:             in,
		reduceFn:       reduceFn,
		batchSize:      batchSize,
		maxConcurrency: opts.MaxConcurrency,
		outWriter:      pw,
		outPipe:        pw.Pipe(),
		global:         make(map[K]V),
	}

	return t, pw.Pipe()
}

func (t *reduceByKeyTask[K, V]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.in == nil || t.outWriter.IsFull() {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.in.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.in.SplitCount(); known && count == 0 && active == 0 {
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

	target := t.maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *reduceByKeyTask[K, V]) RunOne(ctx context.Context) error {
	if t.in == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[KV[K, V]]
	n, err := t.in.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("reduceByKey read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	localMap := make(map[K]V)
	buf := make([]KV[K, V], 256)

	for {
		nr, rErr := split.Read(ctx, buf)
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
			return fmt.Errorf("reduceByKey read split elements: %w", rErr)
		}
	}

	if len(localMap) > 0 {
		t.mergeGlobal(localMap)
	}

	return err
}

func (t *reduceByKeyTask[K, V]) mergeGlobal(localMap map[K]V) {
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

func (t *reduceByKeyTask[K, V]) snapshotGlobal() []KV[K, V] {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := make([]KV[K, V], 0, len(t.global))
	for k, v := range t.global {
		items = append(items, KV[K, V]{Key: k, Value: v})
	}
	return items
}

func (t *reduceByKeyTask[K, V]) globalCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.global)
}

func (t *reduceByKeyTask[K, V]) RunFinalize(ctx context.Context) error {
	items := t.snapshotGlobal()

	for cursor := 0; cursor < len(items); cursor += t.batchSize {
		end := cursor + t.batchSize
		if end > len(items) {
			end = len(items)
		}
		batch := items[cursor:end]
		sp := flowz.NewSliceSplit(batch, true)
		if _, err := t.outWriter.SendSplits(ctx, []flowz.Split[KV[K, V]]{sp}); err != nil {
			return fmt.Errorf("reduceByKey send splits: %w", err)
		}
	}

	if err := t.outWriter.Close(); err != nil {
		return fmt.Errorf("reduceByKey close writer: %w", err)
	}
	return nil
}

func (t *reduceByKeyTask[K, V]) StageSnapshot() metric.StageSnapshot {
	snap := t.outPipe.Metrics()
	snap.ElementsOut = int64(t.globalCount())
	return metric.NewStageSnapshot("reduce_by_key", snap)
}
