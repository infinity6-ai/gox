package flowztkconsume

import "context"

type Options[T any, S any, R any] struct {
	MaxConcurrency int
	BeginResult    func(ctx context.Context) (R, error)
	BeginSlice     func(ctx context.Context) (S, error)
	Consume        func(ctx context.Context, acc S, consume func(elements []T) (int, error)) error
	FinalizeSlice  func(ctx context.Context, acc S) error
	Reduce         func(ctx context.Context, result R, splits []S) error
	FinalizeResult func(ctx context.Context, result R) error
}
