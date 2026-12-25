package flowztkcollect

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// First reads the first element from the pipe and returns it.
// If the pipe is empty, it returns an empty optional.
// If the pipe encounters an error before yielding the first element, the error is returned.
func First[T any](ctx context.Context, in flowz.Pipe[T]) (optionalz.Optional[T], error) {
	if in == nil {
		return optionalz.Empty[T](), fmt.Errorf("flowztkcollect: pipe is nil")
	}

	var splitBuf [1]flowz.Split[T]
	for {
		n, err := in.ReadSplits(ctx, splitBuf[:])
		if n > 0 {
			sp := splitBuf[0]
			defer sp.Close()

			var itemBuf [1]T
			for {
				readN, readErr := sp.Read(ctx, itemBuf[:], 1)
				if readN > 0 {
					return optionalz.Present(itemBuf[0]), nil
				}
				if readErr == io.EOF {
					break
				}
				if readErr != nil {
					return optionalz.Empty[T](), fmt.Errorf("flowztkcollect first read split: %w", readErr)
				}
			}
		}
		if err == io.EOF {
			return optionalz.Empty[T](), nil
		}
		if err != nil {
			return optionalz.Empty[T](), fmt.Errorf("flowztkcollect first read splits: %w", err)
		}
	}
}
