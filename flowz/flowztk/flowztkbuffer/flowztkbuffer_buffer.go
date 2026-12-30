package flowztkbuffer

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/dynchan"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

type bufferCountingSplit[T any] struct {
	flowz.Split[T]
	counter *atomic.Int64
}

func (s *bufferCountingSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	n, err := s.Split.Read(ctx, out, max)
	if n > 0 && s.counter != nil {
		s.counter.Add(int64(n))
	}
	return n, err
}

// BufferOptions is an alias to flowz.BufferOptions for configuring stage buffer constraints.
type BufferOptions = flowz.BufferOptions

// Buffer creates an on-demand, byte-budgeted stage buffer that smooths bursts
// without spawning uncoordinated background goroutines.
func Buffer[T any](in flowz.Pipe[T], opts BufferOptions) flowz.Pipe[T] {
	ch := dynchan.New[flowz.Split[T]](dynchan.Options{
		MinBytes: opts.MinBytes,
		MaxBytes: opts.MaxBytes,
	})
	return &BufferPipe[T]{
		in: in,
		ch: ch,
	}
}

// BufferPipe buffers splits between pipeline stages using a dynamic byte-bounded ring buffer.
type BufferPipe[T any] struct {
	mu          sync.Mutex
	in          flowz.Pipe[T]
	ch          *dynchan.DynChan[flowz.Split[T]]
	metrics     metric.AtomicMetrics
	upstreamEOF bool
}

func (b *BufferPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	// If buffer is empty and upstream is not EOF, pull splits from upstream
	if b.ch.Len() == 0 && !b.upstreamEOF {
		inSplits := make([]flowz.Split[T], len(dst))
		n, err := b.in.ReadSplits(ctx, inSplits)
		if n > 0 {
			for i := 0; i < n; i++ {
				sp := inSplits[i]
				if l, ok := sp.ElementTotal().Get(); ok && l >= 0 {
					b.metrics.ElementsIn.Add(int64(l))
				} else {
					sp = &bufferCountingSplit[T]{Split: sp, counter: &b.metrics.ElementsIn}
				}
				if pushErr := b.ch.Push(ctx, sp); pushErr != nil {
					return 0, fmt.Errorf("buffer stage push split: %w", pushErr)
				}
			}
		}
		if err == io.EOF {
			b.upstreamEOF = true
			_ = b.ch.Close()
		} else if err != nil {
			return 0, fmt.Errorf("buffer stage pull upstream: %w", err)
		}
	}

	// Pop available splits from buffer
	n, err := b.ch.PopBatch(ctx, dst)
	if n > 0 {
		for i := 0; i < n; i++ {
			if l, ok := dst[i].ElementTotal().Get(); ok && l >= 0 {
				b.metrics.ElementsOut.Add(int64(l))
			} else {
				dst[i] = &bufferCountingSplit[T]{Split: dst[i], counter: &b.metrics.ElementsOut}
			}
		}
	}
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("buffer stage pop splits: %w", err)
	}
	return n, err
}

func (b *BufferPipe[T]) GetName() string {
	return fmt.Sprintf("buffered(%s)", b.in.GetName())
}

func (b *BufferPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.upstreamEOF {
		return optionalz.Present(b.ch.Len())
	}
	return b.in.GetSplitTotal()
}

func (b *BufferPipe[T]) IsSplitsOrdered() bool {
	return b.in.IsSplitsOrdered()
}

func (b *BufferPipe[T]) IsSplitsStatic() bool {
	return b.in.IsSplitsStatic()
}

func (b *BufferPipe[T]) IsElementsOrdered() bool {
	return b.in.IsElementsOrdered()
}

func (b *BufferPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	snap := b.metrics.Snapshot()
	if snap.TotalElements == nil && b.in != nil {
		snap.TotalElements = b.in.GetMetrics().TotalElements
	}
	if snap.TotalWork == nil && b.in != nil {
		snap.TotalWork = b.in.GetMetrics().TotalWork
	}
	if b.in != nil {
		snap.Pipes = []metric.PipeSnapshot{
			flowz.InPipeSnapshot(b.in),
		}
	}
	snap.BufferUsedBytes = b.ch.ByteSize()
	snap.BufferLimitBytes = b.ch.Limit()
	return snap
}

func (b *BufferPipe[T]) IsReadyNewSplits() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	buffered := b.ch.Len()
	if buffered > 0 {
		return buffered
	}
	if b.upstreamEOF {
		return 0
	}
	return b.in.IsReadyNewSplits()
}

func (b *BufferPipe[T]) IsReadyToRead() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	buffered := b.ch.Len()
	if buffered > 0 {
		return buffered
	}
	if b.upstreamEOF {
		return 0
	}
	return b.in.IsReadyToRead()
}

func (b *BufferPipe[T]) IsFull() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ch.IsFull()
}
