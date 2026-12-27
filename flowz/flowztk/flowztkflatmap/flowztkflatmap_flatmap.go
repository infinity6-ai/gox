package flowztkflatmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

// Split creates a Split that lazily transforms each element of In into zero or more elements of Out.
func Split[In, Out any](sp flowz.Split[In], fn func(In) []Out) flowz.Split[Out] {
	s := &FlatMapSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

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

// FlatMapSplit lazily maps elements from sp into zero or more output elements.
type FlatMapSplit[In, Out any] struct {
	flowz.MemoryFetcher[Out]
	sp    flowz.Split[In]
	fn    func(In) []Out
	inBuf []In
	buf   []Out
}

func (s *FlatMapSplit[In, Out]) fetch(ctx context.Context, out []Out, max int) (int, error) {
	if out != nil && max > len(out) {
		panic("flowz: max cannot be greater than len(out)")
	}
	if max <= 0 {
		return 0, nil
	}

	written := 0

	for written < max {
		if len(s.buf) > 0 {
			count := min(len(s.buf), max-written)
			if out != nil {
				copy(out[written:written+count], s.buf[:count])
			}
			written += count
			s.buf = s.buf[count:]
			if len(s.buf) == 0 {
				s.buf = nil
			}
			continue
		}

		if cap(s.inBuf) < 16 {
			s.inBuf = make([]In, 16)
		} else {
			s.inBuf = s.inBuf[:16]
		}

		n, err := s.sp.Read(ctx, s.inBuf, len(s.inBuf))
		if err != nil && err != io.EOF {
			return written, fmt.Errorf("flatmap split read upstream: %w", err)
		}

		for i := 0; i < n; i++ {
			produced := s.fn(s.inBuf[i])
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

		if n == 0 {
			break
		}
	}

	return written, nil
}

func (s *FlatMapSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *FlatMapSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FlatMapSplit[In, Out]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("flatmap split close: %w", err)
	}
	return nil
}

func (s *FlatMapSplit[In, Out]) ByteSize() int {
	var zero Out
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize() + len(s.buf)*sz
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	return bufBytes + 64*sz
}
