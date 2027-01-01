package flowztkmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

// MapOptional creates a Pipe that lazily transforms and conditionally filters elements across splits.
func MapOptional[In, Out any](in flowz.Pipe[In], fn func(In) optionalz.Optional[Out]) flowz.Pipe[Out] {
	return flowztktransform.New(in, flowztktransform.Options[In, Out, any, any]{
		Name: fmt.Sprintf("mapopt(%s)", in.GetName()),
		BeginSplits: func(ctx context.Context, state flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[any]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[any]{
					ElementTotal: optionalz.Empty[int](),
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[In, any, any], out []Out) (int, error) {
			written := 0
			inBuf := make([]In, len(out))
			for written < len(out) {
				needed := len(out) - written
				n, err := state.Fetch(ctx, inBuf[:needed], needed)
				for i := 0; i < n; i++ {
					if opt := fn(inBuf[i]); opt.IsPresent() {
						out[written] = opt.Must()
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
					return written, fmt.Errorf("map optional fetch: %w", err)
				}
				if n == 0 {
					break
				}
			}
			return written, nil
		},
	})
}
