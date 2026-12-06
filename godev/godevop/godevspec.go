package godevop

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/errorz"
)

type GodevOperation interface {
	Execute(ctx context.Context) error
}

func Execute[T GodevOperation](ctx context.Context, v T) (T, error) {
	err := v.Execute(ctx)
	return v, err
}

func MustExecute[T GodevOperation](ctx context.Context, v T) T {
	ret, err := Execute(ctx, v)
	errorz.Check(err)
	return ret
}
