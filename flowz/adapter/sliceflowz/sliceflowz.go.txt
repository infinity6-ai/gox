package sliceflowz

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// NewSplit creates a Split backed by the provided in-memory slice.
func NewSplit[T any](items []T, ordered bool) flowz.Split[T] {
	return flowz.NewSliceSplit(items, ordered)
}

// NewPipe creates a Pipe that streams the provided slice in batches of batchSize.
func NewPipe[T any](items []T, batchSize int) flowz.Pipe[T] {
	if batchSize <= 0 {
		batchSize = 100
	}
	var zero T
	p := &slicePipe[T]{
		name:            fmt.Sprintf("slice_pipe[%T]", zero),
		items:           items,
		batchSize:       batchSize,
		splitsOrdered:   true,
		elementsOrdered: true,
	}
	p.metrics.ElementsIn.Store(int64(len(items)))
	p.metrics.SetTotalElements(int64(len(items)))
	return p
}

// slicePipe streams an in-memory slice in vectorized splits.
type slicePipe[T any] struct {
	name            string
	mu              sync.Mutex
	items           []T
	batchSize       int
	cursor          int
	splitsOrdered   bool
	elementsOrdered bool
	metrics         metric.AtomicMetrics
}

func (p *slicePipe[T]) GetName() string {
	return p.name
}

func (p *slicePipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("sliceflowz read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cursor >= len(p.items) {
		p.cursor++
		return 0, io.EOF
	}

	n := 0
	for n < len(dst) && p.cursor < len(p.items) {
		end := p.cursor + p.batchSize
		if end > len(p.items) {
			end = len(p.items)
		}

		splitItems := p.items[p.cursor:end]
		p.cursor = end
		dst[n] = flowz.NewSliceSplit(splitItems, p.elementsOrdered)
		n++
		p.metrics.ElementsOut.Add(int64(len(splitItems)))
	}

	return n, nil
}

func (p *slicePipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.items) - p.cursor
	if rem <= 0 {
		return optionalz.Present(0)
	}
	splits := (rem + p.batchSize - 1) / p.batchSize
	return optionalz.Present(splits)
}

func (p *slicePipe[T]) IsSplitsOrdered() bool {
	return p.splitsOrdered
}

func (p *slicePipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *slicePipe[T]) IsElementsOrdered() bool {
	return p.elementsOrdered
}

func (p *slicePipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *slicePipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.items) - p.cursor
	if rem <= 0 {
		if p.cursor <= len(p.items) {
			return 1
		}
		return 0
	}
	return (rem + p.batchSize - 1) / p.batchSize
}

func (p *slicePipe[T]) IsReadyToRead() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.items) - p.cursor
	if rem <= 0 {
		return 0
	}
	return rem
}

func (p *slicePipe[T]) IsFull() bool {
	return false
}
