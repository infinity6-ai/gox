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

// MapOptionalSplit creates a Split that lazily transforms and conditionally filters elements.
func MapOptionalSplit[In, Out any](sp flowz.Split[In], fn func(In) optionalz.Optional[Out]) flowz.Split[Out] {
	s := &MapOptSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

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

// MapOptSplit lazily transforms and filters elements from sp using fn.
type MapOptSplit[In, Out any] struct {
	flowz.MemoryFetcher[Out]
	sp    flowz.Split[In]
	fn    func(In) optionalz.Optional[Out]
	inBuf []In
}

func (s *MapOptSplit[In, Out]) fetch(ctx context.Context, out []Out, max int) (int, error) {
	if out != nil && max > len(out) {
		panic("flowz: max cannot be greater than len(out)")
	}
	if max <= 0 {
		return 0, nil
	}

	written := 0

	for written < max {
		needed := max - written
		if cap(s.inBuf) < needed {
			s.inBuf = make([]In, needed)
		} else {
			s.inBuf = s.inBuf[:needed]
		}

		n, err := s.sp.Read(ctx, s.inBuf, needed)
		if err != nil && err != io.EOF {
			return written, fmt.Errorf("mapopt split fetch upstream: %w", err)
		}

		for i := 0; i < n; i++ {
			opt := s.fn(s.inBuf[i])
			if opt.IsPresent() {
				if out != nil {
					out[written] = opt.Must()
				}
				written++
			}
		}

		if err == io.EOF {
			if written > 0 {
				return written, nil
			}
			return 0, io.EOF
		}

		if n == 0 {
			break
		}
	}

	return written, nil
}

func (s *MapOptSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *MapOptSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *MapOptSplit[In, Out]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("mapopt split close: %w", err)
	}
	return nil
}

func (s *MapOptSplit[In, Out]) ByteSize() int {
	var zero Out
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize()
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	return bufBytes + 64*sz
}
