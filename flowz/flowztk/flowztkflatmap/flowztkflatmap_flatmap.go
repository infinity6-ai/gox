package flowztkflatmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that lazily transforms each element of In into zero or more elements of Out.
func Split[In, Out any](sp flowz.Split[In], fn func(In) []Out) flowz.Split[Out] {
	return &FlatMapSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
}

// FlatMap creates a Pipe that lazily transforms each element of In into zero or more elements of Out.
func FlatMap[In, Out any](in flowz.Pipe[In], fn func(In) []Out) flowz.Pipe[Out] {
	return &FlatMapPipe[In, Out]{
		in: in,
		fn: fn,
	}
}

// FlatMapPipe lazily transforms elements across splits into zero or more output elements.
type FlatMapPipe[In, Out any] struct {
	in      flowz.Pipe[In]
	fn      func(In) []Out
	metrics metric.AtomicMetrics
}

func (m *FlatMapPipe[In, Out]) ReadSplits(ctx context.Context, dst []flowz.Split[Out]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[In], len(dst))
	n, err := m.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("flatmap pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = Split(inSplits[i], m.fn)
		m.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (m *FlatMapPipe[In, Out]) Name() string {
	return fmt.Sprintf("flatmapped(%s)", m.in.Name())
}

func (m *FlatMapPipe[In, Out]) SplitCount() (int, bool) {
	return m.in.SplitCount()
}

func (m *FlatMapPipe[In, Out]) IsSplitsOrdered() bool {
	return m.in.IsSplitsOrdered()
}

func (m *FlatMapPipe[In, Out]) IsElementsOrdered() bool {
	return m.in.IsElementsOrdered()
}

func (m *FlatMapPipe[In, Out]) Metrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

func (m *FlatMapPipe[In, Out]) ReadyNewSplits() int {
	if ra, ok := m.in.(flowz.ReadinessAware); ok {
		return ra.ReadyNewSplits()
	}
	return 1
}

func (m *FlatMapPipe[In, Out]) ReadyToRead() int {
	if ra, ok := m.in.(flowz.ReadinessAware); ok {
		return ra.ReadyToRead()
	}
	return 1
}

func (m *FlatMapPipe[In, Out]) IsFull() bool {
	if ra, ok := m.in.(flowz.ReadinessAware); ok {
		return ra.IsFull()
	}
	return false
}

// FlatMapSplit lazily maps elements from sp into zero or more output elements.
type FlatMapSplit[In, Out any] struct {
	sp          flowz.Split[In]
	fn          func(In) []Out
	buf         []Out
	inBuf       []In
	upstreamEOF bool
}

func (s *FlatMapSplit[In, Out]) Read(ctx context.Context, dst []Out) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	written := 0

	for written < len(dst) {
		// 1. Drain pending buffer if any
		if len(s.buf) > 0 {
			n := copy(dst[written:], s.buf)
			written += n
			s.buf = s.buf[n:]
			if len(s.buf) == 0 {
				s.buf = nil
			}
			if written == len(dst) {
				return written, nil
			}
		}

		if s.upstreamEOF {
			if written > 0 {
				return written, nil
			}
			return 0, io.EOF
		}

		// 2. Read next batch of In items from upstream split
		if len(s.inBuf) == 0 {
			s.inBuf = make([]In, 64)
		}
		nIn, inErr := s.sp.Read(ctx, s.inBuf)
		if nIn > 0 {
			for i := 0; i < nIn; i++ {
				outs := s.fn(s.inBuf[i])
				if len(outs) == 0 {
					continue
				}
				space := len(dst) - written
				if space > 0 {
					copied := copy(dst[written:], outs)
					written += copied
					if copied < len(outs) {
						s.buf = append(s.buf, outs[copied:]...)
					}
				} else {
					s.buf = append(s.buf, outs...)
				}
			}
		}

		if inErr == io.EOF {
			s.upstreamEOF = true
			if len(s.buf) == 0 {
				return written, io.EOF
			}
			return written, nil
		} else if inErr != nil {
			return written, fmt.Errorf("flatmap split read upstream: %w", inErr)
		}
	}

	return written, nil
}

func (s *FlatMapSplit[In, Out]) Len() (int, bool) {
	return 0, false
}

func (s *FlatMapSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FlatMapSplit[In, Out]) Close() error {
	s.buf = nil
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("flatmap split close: %w", err)
	}
	return nil
}

func (s *FlatMapSplit[In, Out]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	var zero Out
	return 100 * element.SizeOf(zero)
}
