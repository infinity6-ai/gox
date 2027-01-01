package flowztkkey

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

// Map creates a Pipe that lazily transforms elements of In to KV[K, In]
// using a context-aware key function that can return an error.
func Map[In any, K comparable](in flowz.Pipe[In], keyFn func(context.Context, In) (K, error)) flowz.Pipe[KV[K, In]] {
	return flowztktransform.New(in, flowztktransform.Options[In, KV[K, In], any, any]{
		Name: fmt.Sprintf("keyed(%s)", in.GetName()),
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[In, any, any], out []KV[K, In]) (int, error) {
			inBuf := make([]In, len(out))
			n, err := state.Fetch(ctx, inBuf, len(out))
			if err != nil && err != io.EOF && n == 0 {
				return 0, fmt.Errorf("failed to fetch upstream elements: %w", err)
			}
			for i := 0; i < n; i++ {
				k, kerr := keyFn(ctx, inBuf[i])
				if kerr != nil {
					return i, fmt.Errorf("failed to map key: %w", kerr)
				}
				out[i] = KV[K, In]{
					Key:   k,
					Value: inBuf[i],
				}
			}
			if err != nil && err != io.EOF {
				return n, fmt.Errorf("failed to fetch upstream elements: %w", err)
			}
			return n, err
		},
	})
}
