package flowztktap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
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
	return flowztktransform.New(in, flowztktransform.Options[T, T, any, any]{
		Name: fmt.Sprintf("tapped(%s)", in.GetName()),
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[T, any, any], out []T) (int, error) {
			n, err := state.Fetch(ctx, out, len(out))
			for i := 0; i < n; i++ {
				fn(out[i])
			}
			return n, err
		},
	})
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
