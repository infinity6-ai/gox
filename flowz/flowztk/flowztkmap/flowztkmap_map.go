package flowztkmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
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
	return flowztktransform.New(in, flowztktransform.Options[In, Out, any, any]{
		Name: fmt.Sprintf("mapped(%s)", in.GetName()),
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[In, any, any], out []Out) (int, error) {
			inBuf := make([]In, len(out))
			n, err := state.Fetch(ctx, inBuf, len(out))
			for i := 0; i < n; i++ {
				out[i] = fn(inBuf[i])
			}
			return n, err
		},
	})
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

	if cap(s.inBuf) < max {
		s.inBuf = make([]In, max)
	} else {
		s.inBuf = s.inBuf[:max]
	}

	n, err := s.sp.Read(ctx, s.inBuf, max)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("map split read: %w", err)
	}

	for i := 0; i < n; i++ {
		out[i] = s.fn(s.inBuf[i])
	}

	return n, err
}

func (s *MapSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return s.sp.ElementTotal()
}

func (s *MapSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *MapSplit[In, Out]) Close() error {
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
