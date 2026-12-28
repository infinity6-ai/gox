package flowztkwindow

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

type windowSplitState[I, O, S any] struct {
	info        Info
	userState   S
	buf         []O
	inBuf       []I
	upstreamEOF bool
	endCalled   bool
}

// New creates a pull-based windowing transform Pipe wrapping in with opts.
func New[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	if in == nil {
		panic("flowztkwindow: input pipe must not be nil")
	}
	if opts.AccSplit == nil {
		panic("flowztkwindow: AccSplit must not be nil")
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("windowed(%s)", in.GetName())
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 64
	}

	return flowztktransform.New(in, flowztktransform.Options[I, O, *windowSplitState[I, O, S], any]{
		Name: name,
		BeginSplits: func(ctx context.Context, pipe flowztktransform.PipeState[any], inSplits []flowz.SplitInfo, outConfigs []flowztktransform.SplitConfig[*windowSplitState[I, O, S]]) (int, error) {
			for i := range outConfigs {
				info := Info{
					Split: inSplits[i],
					Pipe:  pipe.Params.InputPipe,
				}

				var userState S
				var splitCfg SplitConfig
				if opts.BeginSplit != nil {
					var err error
					userState, splitCfg, err = opts.BeginSplit(ctx, info)
					if err != nil {
						return 0, fmt.Errorf("flowztkwindow begin split: %w", err)
					}
				}

				outConfigs[i] = flowztktransform.SplitConfig[*windowSplitState[I, O, S]]{
					ElementTotal: splitCfg.ElementTotal,
					State: &windowSplitState[I, O, S]{
						info:      info,
						userState: userState,
						inBuf:     make([]I, batchSize),
					},
				}
			}
			return len(outConfigs), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[I, *windowSplitState[I, O, S], any], out []O) (int, error) {
			s := state.State
			written := 0

			for written < len(out) {
				// 1. Drain pending output elements from prior accumulations
				if len(s.buf) > 0 {
					n := min(len(s.buf), len(out)-written)
					copy(out[written:written+n], s.buf[:n])
					written += n
					s.buf = s.buf[n:]
					continue
				}

				// 2. If upstream reached EOF on a previous fetch, stop reading
				if s.upstreamEOF {
					break
				}

				// 3. Fetch next batch of elements from upstream
				n, err := state.Fetch(ctx, s.inBuf, len(s.inBuf))
				if err == io.EOF {
					s.upstreamEOF = true
				} else if err != nil {
					return written, fmt.Errorf("flowztkwindow fetch upstream: %w", err)
				}

				// 4. Feed fetched items into AccSplit
				for i := 0; i < n; i++ {
					nextStateOpt, produced, accErr := opts.AccSplit(ctx, s.info, s.inBuf[i], s.userState)
					if accErr != nil {
						return written, fmt.Errorf("flowztkwindow acc split: %w", accErr)
					}
					if len(produced) > 0 {
						s.buf = append(s.buf, produced...)
					}
					if nextStateOpt.IsPresent() {
						s.userState = nextStateOpt.Must()
					} else {
						// Window closed: reset state via BeginSplit
						if opts.BeginSplit != nil {
							freshState, _, beginErr := opts.BeginSplit(ctx, s.info)
							if beginErr != nil {
								return written, fmt.Errorf("flowztkwindow reset begin split: %w", beginErr)
							}
							s.userState = freshState
						} else {
							var zero S
							s.userState = zero
						}
					}
				}

				// 5. If outputs were produced, loop to drain them into out
				if len(s.buf) > 0 {
					continue
				}

				// 6. If upstream is EOF and nothing was buffered, break
				if n == 0 && s.upstreamEOF {
					break
				}
			}

			if written > 0 {
				return written, nil
			}
			if s.upstreamEOF {
				return 0, io.EOF
			}
			return 0, nil
		},
		EndSplit: func(ctx context.Context, state flowztktransform.SplitState[I, *windowSplitState[I, O, S], any], out []O) (int, error) {
			s := state.State
			if !s.endCalled {
				s.endCalled = true
				if opts.EndSplit != nil {
					produced, err := opts.EndSplit(ctx, s.info, s.userState)
					if err != nil {
						return 0, fmt.Errorf("flowztkwindow end split: %w", err)
					}
					if len(produced) > 0 {
						s.buf = append(s.buf, produced...)
					}
				}
			}

			if len(s.buf) > 0 {
				n := min(len(s.buf), len(out))
				copy(out[:n], s.buf[:n])
				s.buf = s.buf[n:]
				return n, nil
			}

			return 0, io.EOF
		},
		CloseSplit: func(ctx context.Context, state flowztktransform.SplitState[I, *windowSplitState[I, O, S], any]) {
			if opts.CloseSplit != nil {
				s := state.State
				opts.CloseSplit(ctx, s.info, s.userState)
			}
		},
	})
}

// Window is an alias for New.
func Window[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	return New(in, opts)
}

// Tumbling creates a Pipe that groups elements into non-overlapping chunks of size.
// If size <= 0, size defaults to 100.
func Tumbling[T any](in flowz.Pipe[T], size int) flowz.Pipe[[]T] {
	if size <= 0 {
		size = 100
	}
	return New(in, Options[T, []T, []T]{
		Name: fmt.Sprintf("tumbling(%s, %d)", in.GetName(), size),
		BeginSplit: func(ctx context.Context, info Info) ([]T, SplitConfig, error) {
			var elemTotal optionalz.Optional[int]
			if tot, ok := info.Split.ElementTotal().Get(); ok {
				elemTotal = optionalz.Present((tot + size - 1) / size)
			}
			return make([]T, 0, size), SplitConfig{ElementTotal: elemTotal}, nil
		},
		AccSplit: func(ctx context.Context, info Info, element T, state []T) (optionalz.Optional[[]T], [][]T, error) {
			state = append(state, element)
			if len(state) < size {
				return optionalz.Present(state), nil, nil
			}
			return optionalz.Empty[[]T](), [][]T{state}, nil
		},
		EndSplit: func(ctx context.Context, info Info, state []T) ([][]T, error) {
			if len(state) > 0 {
				return [][]T{state}, nil
			}
			return nil, nil
		},
	})
}

// Sliding creates a Pipe that groups elements into sliding windows of size advancing by slide.
// If size <= 0, size defaults to 100.
// If slide <= 0, slide defaults to size (tumbling).
func Sliding[T any](in flowz.Pipe[T], size, slide int) flowz.Pipe[[]T] {
	if size <= 0 {
		size = 100
	}
	if slide <= 0 {
		slide = size
	}
	return New(in, Options[T, []T, []T]{
		Name: fmt.Sprintf("sliding(%s, %d, %d)", in.GetName(), size, slide),
		BeginSplit: func(ctx context.Context, info Info) ([]T, SplitConfig, error) {
			return make([]T, 0, size), SplitConfig{}, nil
		},
		AccSplit: func(ctx context.Context, info Info, element T, state []T) (optionalz.Optional[[]T], [][]T, error) {
			state = append(state, element)
			if len(state) < size {
				return optionalz.Present(state), nil, nil
			}
			win := make([]T, len(state))
			copy(win, state)
			var next []T
			if slide < len(state) {
				next = make([]T, len(state)-slide, size)
				copy(next, state[slide:])
			} else {
				next = make([]T, 0, size)
			}
			return optionalz.Present(next), [][]T{win}, nil
		},
		EndSplit: func(ctx context.Context, info Info, state []T) ([][]T, error) {
			if len(state) > 0 {
				win := make([]T, len(state))
				copy(win, state)
				return [][]T{win}, nil
			}
			return nil, nil
		},
	})
}
