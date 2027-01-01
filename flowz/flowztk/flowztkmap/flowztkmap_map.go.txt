package flowztkmap

import (
	"context"
	"fmt"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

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
