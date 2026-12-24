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
	return f.in.ReadyNewSplits()
}

func (f *FilterPipe[T]) ReadyToRead() int {
	return f.in.ReadyToRead()
}

func (f *FilterPipe[T]) IsFull() bool {
	return f.in.IsFull()
}

// FilterSplit lazily filters elements from sp using predicate.
type FilterSplit[T any] struct {
	sp          flowz.Split[T]
	predicate   func(T) bool
	buf         []T
	inBuf       []T
	upstreamEOF bool
}

func (s *FilterSplit[T]) fill(ctx context.Context, targetCount int) error {
	if len(s.inBuf) == 0 {
		s.inBuf = make([]T, 64)
	}

	for len(s.buf) < targetCount && !s.upstreamEOF {
		readN, err := s.sp.Read(ctx, s.inBuf)
		for i := 0; i < readN; i++ {
			if s.predicate(s.inBuf[i]) {
				s.buf = append(s.buf, s.inBuf[i])
			}
		}
		if err == io.EOF {
			s.upstreamEOF = true
			break
		}
		if err != nil {
			return fmt.Errorf("filter split fill: %w", err)
		}
		if readN == 0 {
			break
		}
	}
	return nil
}

func (s *FilterSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	if err := s.fill(ctx, len(dst)); err != nil {
		return 0, err
	}

	n := copy(dst, s.buf)
	if n == 0 && s.upstreamEOF {
		return 0, io.EOF
	}
	return n, nil
}

func (s *FilterSplit[T]) Discard(n int) (int, error) {
	if n <= 0 {
		return 0, nil
	}

	discarded := min(n, len(s.buf))
	s.buf = s.buf[discarded:]
	if len(s.buf) == 0 {
		s.buf = nil
	}

	if discarded < n && s.upstreamEOF {
		return discarded, io.EOF
	}
	return discarded, nil
}

func (s *FilterSplit[T]) Read(ctx context.Context, dst []T) (int, error) {
	n, err := s.Peek(ctx, dst)
	if n > 0 {
		d, dErr := s.Discard(n)
		if dErr != nil {
			return d, dErr
		}
		return d, err
	}
	return 0, err
}

func (s *FilterSplit[T]) Len() (int, bool) {
	return 0, false
}

func (s *FilterSplit[T]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FilterSplit[T]) Close() error {
	s.buf = nil
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("filter split close: %w", err)
	}
	return nil
}

func (s *FilterSplit[T]) ByteSize() int {
	var zero T
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := len(s.buf) * sz
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	return bufBytes + 10*sz
}
