package flowztkflatmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

type flatMapState[Out any] struct {
	buf []Out
}

// FlatMap creates a Pipe that lazily transforms each element of In into zero or more elements of Out.
func FlatMap[In, Out any](in flowz.Pipe[In], fn func(In) []Out) flowz.Pipe[Out] {
	return flowztktransform.New(in, flowztktransform.Options[In, Out, *flatMapState[Out], any]{
		Name: fmt.Sprintf("flatmapped(%s)", in.GetName()),
		BeginSplits: func(ctx context.Context, state flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*flatMapState[Out]]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[*flatMapState[Out]]{
					ElementTotal: optionalz.Empty[int](),
					State:        &flatMapState[Out]{},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[In, *flatMapState[Out], any], out []Out) (int, error) {
			s := state.State
			written := 0
			for written < len(out) {
				if len(s.buf) > 0 {
					count := min(len(s.buf), len(out)-written)
					copy(out[written:written+count], s.buf[:count])
					written += count
					s.buf = s.buf[count:]
					continue
				}

				var inBuf [16]In
				n, err := state.Fetch(ctx, inBuf[:], len(inBuf))
				for i := 0; i < n; i++ {
					produced := fn(inBuf[i])
					if len(produced) > 0 {
						s.buf = append(s.buf, produced...)
					}
				}
				if len(s.buf) > 0 {
					continue
				}
				if err == io.EOF {
					if written > 0 {
						return written, nil
					}
					return 0, io.EOF
				}
				if err != nil {
					return written, fmt.Errorf("flatmap fetch: %w", err)
				}
				if n == 0 {
					break
				}
			}
			return written, nil
		},
	})
}
