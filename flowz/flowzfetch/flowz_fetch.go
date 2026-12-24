package flowzfetch

import (
	"context"
	"errors"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

func ParsePartialHandledCount(err error, n int) (int, error) {
	if err == nil {
		return n, nil
	}
	var perr flowz.PartialHandledError
	if errors.As(err, &perr) {
		return perr.HandledCount, nil
	}
	return n, err
}

func ReadMax[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	// err := f(ctx, out, len(out))
	// return flowz.PartialHandledCount(err)
	panic("implement")
}
