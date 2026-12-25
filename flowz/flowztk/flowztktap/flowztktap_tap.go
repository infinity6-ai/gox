package flowztktap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that executes fn on each element passing through without altering it.
func Split[T any](sp flowz.Split[T], fn func(T)) flowz.Split[T] {
	return &TapSplit[T]{
		sp: sp,
		fn: fn,
	}
}

// Tap creates a Pipe that executes fn on each element passing through without altering it.
func Tap[T any](in flowz.Pipe[T], fn func(T)) flowz.Pipe[T] {
	return &TapPipe[T]{
		in: in,
		fn: fn,
	}
}

// TapPipe lazily wraps an input Pipe and applies a side-effect observer fn to each element.
type TapPipe[T any] struct {
	in      flowz.Pipe[T]
	fn      func(T)
	metrics metric.AtomicMetrics
}

func (t *TapPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[T], len(dst))
	n, err := t.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("tap pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = Split(inSplits[i], t.fn)
		t.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (t *TapPipe[T]) GetName() string {
	return fmt.Sprintf("tapped(%s)", t.in.GetName())
}

func (t *TapPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	return t.in.GetSplitTotal()
}

func (t *TapPipe[T]) IsSplitsOrdered() bool {
	return t.in.IsSplitsOrdered()
}

func (t *TapPipe[T]) IsElementsOrdered() bool {
	return t.in.IsElementsOrdered()
}

func (t *TapPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return t.metrics.Snapshot()
}

func (t *TapPipe[T]) IsReadyNewSplits() int {
	return t.in.IsReadyNewSplits()
}

func (t *TapPipe[T]) IsReadyToRead() int {
	return t.in.IsReadyToRead()
}

func (t *TapPipe[T]) IsFull() bool {
	return t.in.IsFull()
}

// TapSplit lazily applies fn to each element read from sp without modifying it.
type TapSplit[T any] struct {
	sp flowz.Split[T]
	fn func(T)
}

func (s *TapSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	n, err := s.sp.Peek(ctx, dst)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("tap split peek: %w", err)
	}
	return n, err
}

func (s *TapSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("tap split read context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out == nil {
		d, err := s.sp.Read(ctx, nil, max)
		if err != nil && err != io.EOF {
			return d, fmt.Errorf("tap split read discard: %w", err)
		}
		return d, err
	}

	if max > len(out) {
		panic("flowz: TapSplit Read max exceeds out slice length")
	}

	n, err := s.sp.Read(ctx, out[:max], max)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("tap split read: %w", err)
	}

	for i := 0; i < n; i++ {
		s.fn(out[i])
	}

	return n, err
}

func (s *TapSplit[T]) ElementTotal() optionalz.Optional[int] {
	return s.sp.ElementTotal()
}

func (s *TapSplit[T]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *TapSplit[T]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("tap split close: %w", err)
	}
	return nil
}

func (s *TapSplit[T]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	rem, _ := s.sp.ElementTotal().Get()
	if rem <= 0 {
		rem = 1
	}
	var zero T
	return rem * element.SizeOf(zero)
}
