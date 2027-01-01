package flowztkfilter

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

// Filter creates a Pipe that lazily filters elements using predicate.
func Filter[T any](in flowz.Pipe[T], predicate func(T) bool) flowz.Pipe[T] {
	return flowztktransform.New(in, flowztktransform.Options[T, T, any, any]{
		Name: fmt.Sprintf("filtered(%s)", in.GetName()),
		BeginSplits: func(ctx context.Context, state flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[any]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[any]{
					ElementTotal: optionalz.Empty[int](),
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[T, any, any], out []T) (int, error) {
			written := 0
			inBuf := make([]T, len(out))
			for written < len(out) {
				needed := len(out) - written
				n, err := state.Fetch(ctx, inBuf[:needed], needed)
				for i := 0; i < n; i++ {
					if predicate(inBuf[i]) {
						out[written] = inBuf[i]
						written++
					}
				}
				if err == io.EOF {
					if written > 0 {
						return written, nil
					}
					return 0, io.EOF
				}
				if err != nil {
					return written, fmt.Errorf("filter fetch: %w", err)
				}
				if n == 0 {
					break
				}
			}
			return written, nil
		},
	})
}
