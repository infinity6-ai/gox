package flowzfetch

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

func Discard[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	panic("implement")
}

func DiscardFully[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	panic("implement") // return PartialHandledError if not fully
}

func DiscardUntilFully[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	panic("implement") // return PartialHandledError if not fully
}

func ReadFully[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	panic("implement") // return PartialHandledError if not fully
}

func ReadUntilFully[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	panic("implement") // return PartialHandledError if not fully
}
