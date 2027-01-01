package flowztkzip

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransformn"
)

// Zip2 pairs elements from in1 and in2 in lockstep using zipFn.
func Zip2[T, O any](in1, in2 flowz.Pipe[T], zipFn func(a, b T) O) flowz.Pipe[O] {
	return flowztktransformn.New([]flowz.Pipe[T]{in1, in2}, flowztktransformn.Options[T, O, any, any]{
		Name:      fmt.Sprintf("zip2(%s, %s)", in1.GetName(), in2.GetName()),
		Readiness: flowztktransformn.ReadinessAll,
		EmitElements: func(ctx context.Context, state flowztktransformn.SplitState[T, any, any], out []O) (int, error) {
			buf1 := make([]T, len(out))
			buf2 := make([]T, len(out))
			n1, err1 := state.Fetches[0](ctx, buf1, len(out))
			n2, err2 := state.Fetches[1](ctx, buf2, len(out))
			count := min(n1, n2)
			for i := 0; i < count; i++ {
				out[i] = zipFn(buf1[i], buf2[i])
			}
			if err1 == io.EOF || err2 == io.EOF {
				return count, io.EOF
			}
			if count == 0 {
				if err1 != nil {
					return 0, fmt.Errorf("zip2 branch 0: %w", err1)
				}
				if err2 != nil {
					return 0, fmt.Errorf("zip2 branch 1: %w", err2)
				}
			}
			return count, nil
		},
	})
}

// Zip3 pairs elements from in1, in2, and in3 in lockstep using zipFn.
func Zip3[T, O any](in1, in2, in3 flowz.Pipe[T], zipFn func(a, b, c T) O) flowz.Pipe[O] {
	return flowztktransformn.New([]flowz.Pipe[T]{in1, in2, in3}, flowztktransformn.Options[T, O, any, any]{
		Name:      fmt.Sprintf("zip3(%s, %s, %s)", in1.GetName(), in2.GetName(), in3.GetName()),
		Readiness: flowztktransformn.ReadinessAll,
		EmitElements: func(ctx context.Context, state flowztktransformn.SplitState[T, any, any], out []O) (int, error) {
			buf1 := make([]T, len(out))
			buf2 := make([]T, len(out))
			buf3 := make([]T, len(out))
			n1, err1 := state.Fetches[0](ctx, buf1, len(out))
			n2, err2 := state.Fetches[1](ctx, buf2, len(out))
			n3, err3 := state.Fetches[2](ctx, buf3, len(out))
			count := min(n1, min(n2, n3))
			for i := 0; i < count; i++ {
				out[i] = zipFn(buf1[i], buf2[i], buf3[i])
			}
			if err1 == io.EOF || err2 == io.EOF || err3 == io.EOF {
				return count, io.EOF
			}
			if count == 0 {
				if err1 != nil {
					return 0, fmt.Errorf("zip3 branch 0: %w", err1)
				}
				if err2 != nil {
					return 0, fmt.Errorf("zip3 branch 1: %w", err2)
				}
				if err3 != nil {
					return 0, fmt.Errorf("zip3 branch 2: %w", err3)
				}
			}
			return count, nil
		},
	})
}

// Zip pairs elements across an arbitrary number of input pipes in lockstep using zipFn.
func Zip[T, O any](inputs []flowz.Pipe[T], zipFn func(items []T) O) flowz.Pipe[O] {
	return flowztktransformn.New(inputs, flowztktransformn.Options[T, O, any, any]{
		Readiness: flowztktransformn.ReadinessAll,
		EmitElements: func(ctx context.Context, state flowztktransformn.SplitState[T, any, any], out []O) (int, error) {
			k := len(state.Fetches)
			if k == 0 {
				return 0, io.EOF
			}
			bufs := make([][]T, k)
			counts := make([]int, k)
			var anyEOF bool
			for b := 0; b < k; b++ {
				bufs[b] = make([]T, len(out))
				n, err := state.Fetches[b](ctx, bufs[b], len(out))
				counts[b] = n
				if err == io.EOF {
					anyEOF = true
				} else if err != nil {
					return 0, fmt.Errorf("zip branch %d: %w", b, err)
				}
			}

			minCount := counts[0]
			for b := 1; b < k; b++ {
				if counts[b] < minCount {
					minCount = counts[b]
				}
			}

			itemTuple := make([]T, k)
			for i := 0; i < minCount; i++ {
				for b := 0; b < k; b++ {
					itemTuple[b] = bufs[b][i]
				}
				out[i] = zipFn(itemTuple)
			}

			if anyEOF {
				return minCount, io.EOF
			}
			return minCount, nil
		},
	})
}
