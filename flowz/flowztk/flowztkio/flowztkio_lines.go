// Package flowztkio provides streaming I/O adapter tasks for flowz.
package flowztkio

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Lines streams lines of text from r as a pure pull-based Pipe[string] without background tasks or buffers.
func Lines(r io.Reader, batchSize int) flowz.Pipe[string] {
	if batchSize <= 0 {
		batchSize = 100
	}
	scanner := bufio.NewScanner(r)

	return genflowz.FromFunc("lines", func(ctx context.Context, out []string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("lines read context: %w", err)
		}
		n := 0
		max := min(len(out), batchSize)
		for n < max {
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					return n, fmt.Errorf("lines scan: %w", err)
				}
				if n > 0 {
					return n, io.EOF
				}
				return 0, io.EOF
			}
			out[n] = scanner.Text()
			n++
		}
		return n, nil
	})
}
