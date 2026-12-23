// Package flowztkconsume provides a parallel terminal consumer task that accumulates per-split state and incrementally reduces splits into a final result.
package flowztkconsume

import "context"

// Options configures the Consumer terminal stage.
type Options[T any, S any, R any] struct {
	// MaxConcurrency specifies the maximum number of worker routines draining splits in parallel. Defaults to 4 if <= 0.
	MaxConcurrency int

	// BeginResult initializes the master result object at DAG start.
	BeginResult func(ctx context.Context) (R, error)

	// BeginSlice initializes an isolated accumulator for one split.
	BeginSlice func(ctx context.Context) (S, error)

	// Consume processes elements of one split into acc using the provided consume reader.
	Consume func(ctx context.Context, acc S, consume func(elements []T) (int, error)) error

	// FinalizeSlice is an optional hook to finalize or post-process acc within the worker goroutine before reduction.
	FinalizeSlice func(ctx context.Context, acc S) error

	// Reduce incrementally folds ready split accumulators into result in sequence order under task synchronization.
	Reduce func(ctx context.Context, result R, splits []S) error

	// FinalizeResult is an optional hook to compute final metrics, flush, or close resources at EOF.
	FinalizeResult func(ctx context.Context, result R) error
}
