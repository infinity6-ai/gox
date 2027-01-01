// Package flowztktopn provides top-N ranking operations for flowz pipelines.
package flowztktopn

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Options configures streaming TopN ranking.
type Options[T any] struct {
	// N limits the output to the top N items.
	N int

	// Less reports whether element a should be ordered before element b.
	Less func(a, b T) bool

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

// TopNOptions is an alias for Options to maintain naming consistency.
type TopNOptions[T any] = Options[T]

type topNTask[T any] struct {
	task.Base
	in             flowz.Pipe[T]
	n              int
	less           func(a, b T) bool
	batchSize      int
	maxConcurrency flowz.Concurrency
	outWriter      flowz.PipeWriter[T]
	outPipe        flowz.Pipe[T]
	mu             sync.Mutex
	globalTop      []T
}

// TopN consumes in, keeps the top N elements according to less, and emits them into an output Pipe.
func TopN[T any](in flowz.Pipe[T], opts Options[T]) (task.Task, flowz.Pipe[T]) {
	n := opts.N
	if n <= 0 {
		n = 10
	}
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

	pw := flowz.NewPipe[T](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	t := &topNTask[T]{
		in:             in,
		n:              n,
		less:           opts.Less,
		batchSize:      batchSize,
		maxConcurrency: opts.MaxConcurrency,
		outWriter:      pw,
		outPipe:        pw.GetPipe(),
	}

	return t, pw.GetPipe()
}

// New is an alias for TopN.
func New[T any](in flowz.Pipe[T], opts Options[T]) (task.Task, flowz.Pipe[T]) {
	return TopN(in, opts)
}

func (t *topNTask[T]) RoutineDemand(ctx context.Context) int {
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

func (t *topNTask[T]) RunOne(ctx context.Context) error {
	if t.in == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[T]
	n, err := t.in.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("topN read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	var localTop []T
	buf := make([]T, 256)

	for {
		nr, rErr := split.Read(ctx, buf, len(buf))
		if nr > 0 {
			localTop = t.mergeTop(localTop, buf[:nr])
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("topN read split elements: %w", rErr)
		}
	}

	if len(localTop) > 0 {
		t.mergeGlobal(localTop)
	}

	return err
}

func (t *topNTask[T]) mergeGlobal(localTop []T) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.globalTop = t.mergeTop(t.globalTop, localTop)
}

func (t *topNTask[T]) snapshotGlobalTop() []T {
	t.mu.Lock()
	defer t.mu.Unlock()
	items := make([]T, len(t.globalTop))
	copy(items, t.globalTop)
	return items
}

func (t *topNTask[T]) globalCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.globalTop)
}

func (t *topNTask[T]) mergeTop(current, incoming []T) []T {
	combined := append(current, incoming...)
	sort.SliceStable(combined, func(i, j int) bool {
		return t.less(combined[i], combined[j])
	})
	if len(combined) > t.n {
		combined = combined[:t.n]
	}
	return combined
}

func (t *topNTask[T]) RunFinalize(ctx context.Context) error {
	items := t.snapshotGlobalTop()

	for cursor := 0; cursor < len(items); cursor += t.batchSize {
		end := cursor + t.batchSize
		if end > len(items) {
			end = len(items)
		}
		batch := items[cursor:end]
		sp := flowz.NewSliceSplit(batch, true)
		if _, err := t.outWriter.SendSplits(ctx, []flowz.Split[T]{sp}); err != nil {
			return fmt.Errorf("topN send split: %w", err)
		}
	}

	if err := t.outWriter.Close(); err != nil {
		return fmt.Errorf("topN close writer: %w", err)
	}
	return nil
}

func (t *topNTask[T]) StageSnapshot() metric.StageSnapshot {
	snap := t.outPipe.GetMetrics()
	snap.ElementsOut = int64(t.globalCount())
	return metric.NewStageSnapshot("top_n", snap)
}
