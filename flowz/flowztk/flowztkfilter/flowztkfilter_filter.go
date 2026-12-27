package flowztkfilter

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

// Split creates a Split that lazily filters elements using predicate.
func Split[T any](sp flowz.Split[T], predicate func(T) bool) flowz.Split[T] {
	s := &FilterSplit[T]{
		sp:        sp,
		predicate: predicate,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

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

// FilterSplit lazily filters elements from sp using predicate.
type FilterSplit[T any] struct {
	flowz.MemoryFetcher[T]
	sp        flowz.Split[T]
	predicate func(T) bool
	inBuf     []T
}

func (s *FilterSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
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
			s.inBuf = make([]T, needed)
		} else {
			s.inBuf = s.inBuf[:needed]
		}

		n, err := s.sp.Read(ctx, s.inBuf, needed)
		if err != nil && err != io.EOF {
			return written, fmt.Errorf("filter split fetch upstream: %w", err)
		}

		for i := 0; i < n; i++ {
			if s.predicate(s.inBuf[i]) {
				if out != nil {
					out[written] = s.inBuf[i]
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

func (s *FilterSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *FilterSplit[T]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FilterSplit[T]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("filter split close: %w", err)
	}
	return nil
}

func (s *FilterSplit[T]) ByteSize() int {
	var zero T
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
