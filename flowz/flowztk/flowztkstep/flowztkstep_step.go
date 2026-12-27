package flowztkstep

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

type stepInternalState[S, O any] struct {
	userState S
	params    SplitParams
	pending   []O
	stepDone  bool
}

// Step creates a pull-based Pipe that lazily processes elements from in using opts.
func Step[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	var splitIndex atomic.Int64

	transformOpts := flowztktransform.Options[I, O, *stepInternalState[S, O], any]{
		Name: opts.Name,
		BeginSplits: func(ctx context.Context, pState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*stepInternalState[S, O]]) (int, error) {
			pipeParams := PipeParams{
				Pipe: pState.Params.OutputPipe,
			}
			for i := range out {
				idx := int(splitIndex.Add(1) - 1)
				params := SplitParams{
					Pipe:  pipeParams,
					Split: in[i],
					Index: idx,
				}

				var userState S
				var err error
				if opts.BeginSplit != nil {
					userState, err = opts.BeginSplit(ctx, params)
					if err != nil {
						return 0, fmt.Errorf("step begin split %d: %w", idx, err)
					}
				}

				out[i] = flowztktransform.SplitConfig[*stepInternalState[S, O]]{
					State: &stepInternalState[S, O]{
						userState: userState,
						params:    params,
					},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[I, *stepInternalState[S, O], any], out []O) (int, error) {
			s := state.State
			if len(out) == 0 {
				return 0, nil
			}

			// Drain existing pending elements first
			if len(s.pending) > 0 {
				n := copy(out, s.pending)
				s.pending = s.pending[n:]
				return n, nil
			}

			if s.stepDone || opts.Step == nil {
				return 0, io.EOF
			}

			written := 0
			emitFn := func(ctx context.Context, batch []O) error {
				if len(batch) == 0 {
					return nil
				}
				rem := len(out) - written
				if rem > 0 {
					take := min(rem, len(batch))
					copy(out[written:written+take], batch[:take])
					written += take
					batch = batch[take:]
				}
				if len(batch) > 0 {
					s.pending = append(s.pending, batch...)
				}
				return nil
			}

			err := opts.Step(ctx, s.params, s.userState, state.Fetch, emitFn)
			if err == io.EOF {
				s.stepDone = true
				if written > 0 {
					return written, nil
				}
				return 0, io.EOF
			}
			if err != nil {
				return written, fmt.Errorf("step process: %w", err)
			}

			return written, nil
		},
		EndSplit: func(ctx context.Context, state flowztktransform.SplitState[I, *stepInternalState[S, O], any], out []O) (int, error) {
			s := state.State
			if len(s.pending) > 0 {
				n := copy(out, s.pending)
				s.pending = s.pending[n:]
				return n, nil
			}

			if opts.EndSplit != nil {
				if err := opts.EndSplit(ctx, s.params, s.userState); err != nil {
					return 0, fmt.Errorf("step end split: %w", err)
				}
			}
			return 0, io.EOF
		},
		CloseSplit: func(ctx context.Context, state flowztktransform.SplitState[I, *stepInternalState[S, O], any]) {
			s := state.State
			if opts.CloseSplit != nil {
				opts.CloseSplit(ctx, s.params, s.userState)
			}
		},
	}

	return flowztktransform.New(in, transformOpts)
}

// Transform is an alias for Step to support stream-transform naming conventions.
func Transform[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	return Step(in, opts)
}
