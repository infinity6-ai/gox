package flowztkmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// MapOptionalSplit creates a Split that lazily transforms and conditionally filters elements.
func MapOptionalSplit[In, Out any](sp flowz.Split[In], fn func(In) optionalz.Optional[Out]) flowz.Split[Out] {
	s := &MapOptSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

// MapOptional creates a Pipe that lazily transforms and conditionally filters elements across splits.
func MapOptional[In, Out any](in flowz.Pipe[In], fn func(In) optionalz.Optional[Out]) flowz.Pipe[Out] {
	return &MapOptPipe[In, Out]{
		in: in,
		fn: fn,
	}
}

type MapOptPipe[In, Out any] struct {
	in      flowz.Pipe[In]
	fn      func(In) optionalz.Optional[Out]
	metrics metric.AtomicMetrics
}

func (m *MapOptPipe[In, Out]) ReadSplits(ctx context.Context, dst []flowz.Split[Out]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[In], len(dst))
	n, err := m.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("map optional pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = MapOptionalSplit(inSplits[i], m.fn)
		m.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (m *MapOptPipe[In, Out]) GetName() string {
	return fmt.Sprintf("mapopt(%s)", m.in.GetName())
}

func (m *MapOptPipe[In, Out]) GetSplitTotal() optionalz.Optional[int] {
	return m.in.GetSplitTotal()
}

func (m *MapOptPipe[In, Out]) IsSplitsOrdered() bool {
	return m.in.IsSplitsOrdered()
}

func (m *MapOptPipe[In, Out]) IsElementsOrdered() bool {
	return m.in.IsElementsOrdered()
}

func (m *MapOptPipe[In, Out]) GetMetrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

type MapOptSplit[In, Out any] struct {
	flowz.MemoryFetcher[Out]
	sp    flowz.Split[In]
	fn    func(In) optionalz.Optional[Out]
	inBuf []In
}

func (s *MapOptSplit[In, Out]) Peek(ctx context.Context, dst []Out) (int, error) {
	return 0, fmt.Errorf("MapOptionalSplit does not support Peek without advancing the upstream cursor")
}

func (s *MapOptSplit[In, Out]) fetch(ctx context.Context, out []Out, max int) (int, error) {
	if out != nil && max > len(out) {
		panic("flowz: max cannot be greater than len(out)")
	}
	if max <= 0 {
		return 0, nil
	}
	if len(s.inBuf) == 0 {
		s.inBuf = make([]In, 64)
	}

	n := 0
	for n < max {
		readN, err := s.sp.Peek(ctx, s.inBuf)
		if readN == 0 {
			if err == io.EOF {
				return n, io.EOF
			}
			if err != nil {
				return n, fmt.Errorf("mapopt split peek upstream: %w", err)
			}
			break
		}

		consumedUpstream := 0
		for i := 0; i < readN && n < max; i++ {
			consumedUpstream++
			if v, ok := s.fn(s.inBuf[i]).Get(); ok {
				if out != nil {
					out[n] = v
				}
				n++
			}
		}

		if consumedUpstream > 0 {
			if _, dErr := s.sp.Read(ctx, nil, consumedUpstream); dErr != nil && dErr != io.EOF {
				return n, fmt.Errorf("mapopt split discard upstream: %w", dErr)
			}
		}

		if err == io.EOF && consumedUpstream == readN {
			return n, io.EOF
		}
	}
	return n, nil
}

func (s *MapOptSplit[In, Out]) Read(ctx context.Context, out []Out, max int) (int, error) {
	return s.fetch(ctx, out, max)
}

func (s *MapOptSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *MapOptSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *MapOptSplit[In, Out]) Close() error {
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("mapopt split close: %w", err)
	}
	return nil
}

func (s *MapOptSplit[In, Out]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	rem, _ := s.sp.ElementTotal().Get()
	if rem <= 0 {
		rem = 1
	}
	var zero Out
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	return rem * sz
}

func (m *MapOptPipe[In, Out]) IsReadyNewSplits() int {
	return m.in.IsReadyNewSplits()
}

func (m *MapOptPipe[In, Out]) IsReadyToRead() int {
	return m.in.IsReadyToRead()
}

func (m *MapOptPipe[In, Out]) IsFull() bool {
	return m.in.IsFull()
}
