package flowztkmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that lazily transforms elements of In to Out using fn.
func Split[In, Out any](sp flowz.Split[In], fn func(In) Out) flowz.Split[Out] {
	return &MapSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
}

// Map creates a Pipe that lazily transforms elements of In to Out using fn.
func Map[In, Out any](in flowz.Pipe[In], fn func(In) Out) flowz.Pipe[Out] {
	return &MapPipe[In, Out]{
		in: in,
		fn: fn,
	}
}

// MapPipe wraps an input Pipe and applies fn lazily to every Split read.
type MapPipe[In, Out any] struct {
	in      flowz.Pipe[In]
	fn      func(In) Out
	metrics metric.AtomicMetrics
}

func (m *MapPipe[In, Out]) ReadSplits(ctx context.Context, dst []flowz.Split[Out]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[In], len(dst))
	n, err := m.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("map pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = Split(inSplits[i], m.fn)
		m.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (m *MapPipe[In, Out]) GetName() string {
	return fmt.Sprintf("mapped(%s)", m.in.GetName())
}

func (m *MapPipe[In, Out]) GetSplitTotal() optionalz.Optional[int] {
	return m.in.GetSplitTotal()
}

func (m *MapPipe[In, Out]) IsSplitsOrdered() bool {
	return m.in.IsSplitsOrdered()
}

func (m *MapPipe[In, Out]) IsElementsOrdered() bool {
	return m.in.IsElementsOrdered()
}

func (m *MapPipe[In, Out]) GetMetrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

func (m *MapPipe[In, Out]) IsReadyNewSplits() int {
	return m.in.IsReadyNewSplits()
}

func (m *MapPipe[In, Out]) IsReadyToRead() int {
	return m.in.IsReadyToRead()
}

func (m *MapPipe[In, Out]) IsFull() bool {
	return m.in.IsFull()
}

// MapSplit lazily transforms elements produced by sp using fn.
type MapSplit[In, Out any] struct {
	sp    flowz.Split[In]
	fn    func(In) Out
	inBuf []In
}

func (s *MapSplit[In, Out]) Peek(ctx context.Context, dst []Out) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	if cap(s.inBuf) < len(dst) {
		s.inBuf = make([]In, len(dst))
	} else {
		s.inBuf = s.inBuf[:len(dst)]
	}

	n, err := s.sp.Peek(ctx, s.inBuf)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("map split peek: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = s.fn(s.inBuf[i])
	}

	return n, err
}

func (s *MapSplit[In, Out]) Read(ctx context.Context, out []Out, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("map split read: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out == nil {
		d, err := s.sp.Read(ctx, nil, max)
		if err != nil && err != io.EOF {
			return d, fmt.Errorf("map split read discard: %w", err)
		}
		return d, err
	}

	if max > len(out) {
		panic("flowz: MapSplit Read max exceeds out slice length")
	}

	n, err := s.Peek(ctx, out[:max])
	if n > 0 {
		d, dErr := s.sp.Read(ctx, nil, n)
		if dErr != nil && dErr != io.EOF {
			return d, fmt.Errorf("map split discard upstream: %w", dErr)
		}
		return n, err
	}
	return 0, err
}

func (s *MapSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return s.sp.ElementTotal()
}

func (s *MapSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *MapSplit[In, Out]) Close() error {
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("map split close: %w", err)
	}
	return nil
}

func (s *MapSplit[In, Out]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	rem, _ := s.sp.ElementTotal().Get()
	if rem <= 0 {
		rem = 1
	}
	var zero Out
	return rem * element.SizeOf(zero)
}
