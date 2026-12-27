package flowztktap

import (
	"context"
	"fmt"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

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
