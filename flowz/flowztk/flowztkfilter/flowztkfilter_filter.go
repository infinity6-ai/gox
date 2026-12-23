package flowztkfilter

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that lazily filters elements using predicate.
func Split[T any](sp flowz.Split[T], predicate func(T) bool) flowz.Split[T] {
	return &FilterSplit[T]{
		sp:        sp,
		predicate: predicate,
	}
}

// Filter creates a Pipe that lazily filters elements using predicate.
func Filter[T any](in flowz.Pipe[T], predicate func(T) bool) flowz.Pipe[T] {
	return &FilterPipe[T]{
		in:        in,
		predicate: predicate,
	}
}

// FilterPipe lazily wraps an input Pipe and filters elements across splits.
type FilterPipe[T any] struct {
	in        flowz.Pipe[T]
	predicate func(T) bool
	metrics   metric.AtomicMetrics
}

func (f *FilterPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[T], len(dst))
	n, err := f.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("filter pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = Split(inSplits[i], f.predicate)
		f.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (f *FilterPipe[T]) Name() string {
	return fmt.Sprintf("filtered(%s)", f.in.Name())
}

func (f *FilterPipe[T]) SplitCount() (int, bool) {
	return f.in.SplitCount()
}

func (f *FilterPipe[T]) IsSplitsOrdered() bool {
	return f.in.IsSplitsOrdered()
}

func (f *FilterPipe[T]) IsElementsOrdered() bool {
	return f.in.IsElementsOrdered()
}

func (f *FilterPipe[T]) Metrics() metric.TelemetrySnapshot {
	return f.metrics.Snapshot()
}

func (f *FilterPipe[T]) ReadyNewSplits() int {
	if ra, ok := f.in.(flowz.ReadinessAware); ok {
		return ra.ReadyNewSplits()
	}
	return 1
}

func (f *FilterPipe[T]) ReadyToRead() int {
	if ra, ok := f.in.(flowz.ReadinessAware); ok {
		return ra.ReadyToRead()
	}
	return 1
}

func (f *FilterPipe[T]) IsFull() bool {
	if ra, ok := f.in.(flowz.ReadinessAware); ok {
		return ra.IsFull()
	}
	return false
}

// FilterSplit lazily filters elements from sp using predicate.
type FilterSplit[T any] struct {
	sp        flowz.Split[T]
	predicate func(T) bool
}

func (s *FilterSplit[T]) Read(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inBuf := make([]T, len(dst))
	n := 0

	for n < len(dst) {
		readN, err := s.sp.Read(ctx, inBuf)
		for i := 0; i < readN && n < len(dst); i++ {
			if s.predicate(inBuf[i]) {
				dst[n] = inBuf[i]
				n++
			}
		}

		if err == io.EOF {
			return n, io.EOF
		}
		if err != nil {
			return n, fmt.Errorf("filter split read: %w", err)
		}
		if readN == 0 {
			break
		}
	}

	return n, nil
}

func (s *FilterSplit[T]) Len() (int, bool) {
	return 0, false
}

func (s *FilterSplit[T]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FilterSplit[T]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("filter split close: %w", err)
	}
	return nil
}

func (s *FilterSplit[T]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	var zero T
	return 10 * element.SizeOf(zero)
}
