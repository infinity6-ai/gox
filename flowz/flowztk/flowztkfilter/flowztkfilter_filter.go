package flowztkfilter

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that lazily filters elements using predicate.
func Split[T any](sp flowz.Split[T], predicate func(T) bool) flowz.Split[T] {
	s := &FilterSplit[T]{
		sp:        sp,
		predicate: predicate,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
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

func (f *FilterPipe[T]) GetName() string {
	return fmt.Sprintf("filtered(%s)", f.in.GetName())
}

func (f *FilterPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	return f.in.GetSplitTotal()
}

func (f *FilterPipe[T]) IsSplitsOrdered() bool {
	return f.in.IsSplitsOrdered()
}

func (f *FilterPipe[T]) IsElementsOrdered() bool {
	return f.in.IsElementsOrdered()
}

func (f *FilterPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return f.metrics.Snapshot()
}

func (f *FilterPipe[T]) IsReadyNewSplits() int {
	return f.in.IsReadyNewSplits()
}

func (f *FilterPipe[T]) IsReadyToRead() int {
	return f.in.IsReadyToRead()
}

func (f *FilterPipe[T]) IsFull() bool {
	return f.in.IsFull()
}

// FilterSplit lazily filters elements from sp using predicate.
type FilterSplit[T any] struct {
	flowz.MemoryFetcher[T]
	sp        flowz.Split[T]
	predicate func(T) bool
	inBuf     []T
}

func (s *FilterSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if out != nil && max > len(out) {
		panic("flowz: max cannot be greater than len(out)")
	}
	if max <= 0 {
		return 0, nil
	}
	if len(s.inBuf) == 0 {
		s.inBuf = make([]T, 64)
	}

	n := 0
	for n < max {
		readN, err := s.sp.Peek(ctx, s.inBuf)
		if readN == 0 {
			if err == io.EOF {
				return n, io.EOF
			}
			if err != nil {
				return n, fmt.Errorf("filter split peek upstream: %w", err)
			}
			break
		}

		consumedUpstream := 0
		for i := 0; i < readN && n < max; i++ {
			consumedUpstream++
			if s.predicate(s.inBuf[i]) {
				if out != nil {
					out[n] = s.inBuf[i]
				}
				n++
			}
		}

		if consumedUpstream > 0 {
			if _, dErr := s.sp.Read(ctx, nil, consumedUpstream); dErr != nil && dErr != io.EOF {
				return n, fmt.Errorf("filter split discard upstream: %w", dErr)
			}
		}

		if err == io.EOF && consumedUpstream == readN {
			return n, io.EOF
		}
	}
	return n, nil
}

func (s *FilterSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *FilterSplit[T]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FilterSplit[T]) Close() error {
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("filter split close: %w", err)
	}
	return nil
}

func (s *FilterSplit[T]) ByteSize() int {
	bufBytes := s.MemoryFetcher.ByteSize()
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	var zero T
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	return bufBytes + 10*sz
}
