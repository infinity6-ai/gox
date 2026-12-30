package flowz

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/dynchan"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// pipeBuffer implements both Pipe[T], PipeWriter[T], and ReadinessAware.
type pipeBuffer[T any] struct {
	name            string
	ch              *dynchan.DynChan[Split[T]]
	metrics         metric.AtomicMetrics
	splitsOrdered   bool
	elementsOrdered bool
	closed          atomic.Bool
}

var pipeSeq atomic.Uint64

// NewPipe creates an asynchronous pipe buffer and returns its PipeWriter handle.
func NewPipe[T any](opts BufferOptions) PipeWriter[T] {
	name := opts.Name
	if name == "" {
		id := pipeSeq.Add(1)
		var zero T
		name = fmt.Sprintf("pipe[%T]-%d", zero, id)
	}
	ch := dynchan.New[Split[T]](dynchan.Options{
		MinBytes: opts.MinBytes,
		MaxBytes: opts.MaxBytes,
	})
	return &pipeBuffer[T]{
		name:            name,
		ch:              ch,
		splitsOrdered:   true,
		elementsOrdered: true,
	}
}

func (p *pipeBuffer[T]) GetName() string {
	return p.name
}

func (p *pipeBuffer[T]) GetPipe() Pipe[T] {
	return p
}

func (p *pipeBuffer[T]) SetTotalElements(total int64) {
	p.metrics.SetTotalElements(total)
}

func (p *pipeBuffer[T]) SetTotalWork(total int64) {
	p.metrics.SetTotalWork(total)
}

func (p *pipeBuffer[T]) SetWorkDone(done int64) {
	p.metrics.SetWorkDone(done)
}

type bufferCountingSplit[T any] struct {
	Split[T]
	counter *atomic.Int64
}

func (s *bufferCountingSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	n, err := s.Split.Read(ctx, out, max)
	if n > 0 && s.counter != nil {
		s.counter.Add(int64(n))
	}
	return n, err
}

func (p *pipeBuffer[T]) SendSplits(ctx context.Context, splits []Split[T]) (int, error) {
	if len(splits) == 0 {
		return 0, nil
	}

	sent := 0
	for _, split := range splits {
		if l, ok := split.ElementTotal().Get(); ok && l >= 0 {
			p.metrics.ElementsIn.Add(int64(l))
		} else {
			split = &bufferCountingSplit[T]{Split: split, counter: &p.metrics.ElementsIn}
		}
		if err := p.ch.Push(ctx, split); err != nil {
			return sent, fmt.Errorf("pipe buffer send split: %w", err)
		}
		sent++
	}
	return sent, nil
}

func (p *pipeBuffer[T]) Close() error {
	p.closed.Store(true)
	if err := p.ch.Close(); err != nil {
		return fmt.Errorf("pipe buffer close: %w", err)
	}
	return nil
}

func (p *pipeBuffer[T]) IsFull() bool {
	return p.ch.IsFull()
}

func (p *pipeBuffer[T]) ReadSplits(ctx context.Context, dst []Split[T]) (int, error) {
	n, err := p.ch.PopBatch(ctx, dst)
	if n > 0 {
		for i := 0; i < n; i++ {
			if l, ok := dst[i].ElementTotal().Get(); ok && l >= 0 {
				p.metrics.ElementsOut.Add(int64(l))
			} else {
				dst[i] = &bufferCountingSplit[T]{Split: dst[i], counter: &p.metrics.ElementsOut}
			}
		}
	}
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("pipe buffer read splits: %w", err)
	}
	return n, err
}

func (p *pipeBuffer[T]) GetSplitTotal() optionalz.Optional[int] {
	if p.closed.Load() {
		return optionalz.Present(p.ch.Len())
	}
	return optionalz.Empty[int]()
}

func (p *pipeBuffer[T]) IsSplitsOrdered() bool {
	return p.splitsOrdered
}

func (p *pipeBuffer[T]) IsSplitsStatic() bool {
	return false
}

func (p *pipeBuffer[T]) IsElementsOrdered() bool {
	return p.elementsOrdered
}

func (p *pipeBuffer[T]) GetMetrics() metric.TelemetrySnapshot {
	snap := p.metrics.Snapshot()
	snap.BufferUsedBytes = p.ch.ByteSize()
	snap.BufferLimitBytes = p.ch.Limit()
	return snap
}

func (p *pipeBuffer[T]) IsReadyNewSplits() int {
	if p.closed.Load() && p.ch.Len() == 0 {
		return 1
	}
	return p.ch.Len()
}

func (p *pipeBuffer[T]) IsReadyToRead() int {
	if p.closed.Load() && p.ch.Len() == 0 {
		return 1
	}
	return p.ch.Len()
}

// ProduceWithContext creates a read-only Pipe driven by a scoped producer callback with context.
func ProduceWithContext[T any](ctx context.Context, opts BufferOptions, fn func(ctx context.Context, w PipeWriter[T]) error) Pipe[T] {
	writer := NewPipe[T](opts)
	go func() {
		defer writer.Close()
		_ = fn(ctx, writer)
	}()
	return writer.GetPipe()
}

// Produce creates a read-only Pipe driven by a scoped producer callback.
func Produce[T any](opts BufferOptions, fn func(ctx context.Context, w PipeWriter[T]) error) Pipe[T] {
	return ProduceWithContext(context.Background(), opts, fn)
}
