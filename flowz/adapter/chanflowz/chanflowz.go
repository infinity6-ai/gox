// Package chanpipe adapts Go channels to flowz Pipes and Tasks.
package chanflowz

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// FromOptions configures the FromChan adapter.
type FromOptions struct {
	// Name specifies the identifier for this pipe. Defaults to "chan_pipe[T]".
	Name string

	// BatchSize specifies the maximum elements packed into a single Split. Defaults to 100 if <= 0.
	BatchSize int

	// Unordered, if true, marks the resulting splits and elements as unordered.
	// By default (false), elements from Go channels preserve FIFO ordering.
	Unordered bool
}

// FromChan wraps a Go receive channel as a read-only flowz.Pipe[T] with ReadinessAware support.
func FromChan[T any](ch <-chan T, opts FromOptions) flowz.Pipe[T] {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}
	name := opts.Name
	if name == "" {
		var zero T
		name = fmt.Sprintf("chan_pipe[%T]", zero)
	}

	return &fromChanPipe[T]{
		name:            name,
		ch:              ch,
		batchSize:       batchSize,
		splitsOrdered:   !opts.Unordered,
		elementsOrdered: !opts.Unordered,
	}
}

type fromChanPipe[T any] struct {
	name            string
	mu              sync.Mutex
	ch              <-chan T
	pending         []T
	batchSize       int
	splitsOrdered   bool
	elementsOrdered bool
	closed          bool
	eofReported     bool
	metrics         metric.AtomicMetrics
}

func (p *fromChanPipe[T]) GetName() string {
	return p.name
}

func (p *fromChanPipe[T]) checkClosed() {
	if p.closed || len(p.ch) > 0 {
		return
	}
	select {
	case item, ok := <-p.ch:
		if !ok {
			p.closed = true
		} else {
			p.pending = append(p.pending, item)
		}
	default:
	}
}

// drainBatch greedily collects up to batchSize items from pending and ch without blocking.
func (p *fromChanPipe[T]) drainBatch() []T {
	items := make([]T, 0, p.batchSize)

	// 1. Drain from pending items first
	for len(items) < p.batchSize && len(p.pending) > 0 {
		items = append(items, p.pending[0])
		p.pending = p.pending[1:]
	}

	// 2. Non-blocking drain from channel
	for len(items) < p.batchSize && !p.closed {
		select {
		case item, ok := <-p.ch:
			if !ok {
				p.closed = true
				return items
			}
			items = append(items, item)
		default:
			return items
		}
	}

	return items
}

func (p *fromChanPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("chanflowz read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.checkClosed()

	if p.closed && len(p.pending) == 0 {
		p.eofReported = true
		return 0, io.EOF
	}

	// Ensure at least one item is available before packing splits (blocking wait if needed)
	if len(p.pending) == 0 {
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("chanflowz read splits: %w", ctx.Err())
		case item, ok := <-p.ch:
			if !ok {
				p.closed = true
				p.eofReported = true
				return 0, io.EOF
			}
			p.pending = append(p.pending, item)
		}
	}

	splitsRead := 0
	for splitsRead < len(dst) {
		items := p.drainBatch()
		if len(items) == 0 {
			break
		}
		dst[splitsRead] = flowz.NewSliceSplit(items, p.elementsOrdered)
		p.metrics.ElementsOut.Add(int64(len(items)))
		splitsRead++
	}

	return splitsRead, nil
}

func (p *fromChanPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.checkClosed()
	if p.closed && len(p.pending) == 0 {
		return optionalz.Present(0)
	}
	return optionalz.Empty[int]()
}

func (p *fromChanPipe[T]) IsSplitsOrdered() bool {
	return p.splitsOrdered
}

func (p *fromChanPipe[T]) IsSplitsStatic() bool {
	return false
}

func (p *fromChanPipe[T]) IsElementsOrdered() bool {
	return p.elementsOrdered
}

func (p *fromChanPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *fromChanPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.checkClosed()

	if p.closed && len(p.pending) == 0 {
		if !p.eofReported {
			return 1 // Signal readiness for final EOF read
		}
		return 0
	}

	avail := len(p.pending) + len(p.ch)
	if avail > 0 {
		return (avail + p.batchSize - 1) / p.batchSize
	}
	// For unbuffered open channels, allow 1 routine to rendezvous
	if cap(p.ch) == 0 && !p.closed {
		return 1
	}
	return 0
}

func (p *fromChanPipe[T]) IsReadyToRead() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.checkClosed()

	if p.closed && len(p.pending) == 0 {
		return 0
	}

	avail := len(p.pending) + len(p.ch)
	if avail > 0 {
		return avail
	}
	if cap(p.ch) == 0 && !p.closed {
		return 1
	}
	return 0
}

func (p *fromChanPipe[T]) IsFull() bool {
	return false
}
