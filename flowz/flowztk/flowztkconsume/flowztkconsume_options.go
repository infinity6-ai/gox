// Package flowztkconsume provides a parallel terminal consumer task that accumulates per-split state and incrementally reduces splits into a final result.
package flowztkconsume

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

type PipeInfo interface {
	Name() string
	SplitCount() (int, bool)
	IsSplitsOrdered() bool
	IsElementsOrdered() bool
}

type SplitInfo interface {
	Len() (int, bool)
	IsOrdered() bool
}

type Control struct {
	MaxConcurrency         flowz.Concurrency
	MaxPendingSplits       int
	IgnoreSplitsOrdering   bool
	IgnoreElementsOrdering bool
}

type PipeParams struct {
	Params Control
	Pipe   PipeInfo
	Split  SplitInfo
}

type SplitParams struct {
	Pipe  PipeParams
	Split SplitInfo
}

// Options configures the Consumer terminal stage.
type Options[T any, S any, R any] struct {
	// MaxConcurrency specifies the maximum number of worker routines draining splits in parallel.
	// A value <= 0 represents unconstrained concurrency (scaling up to available scheduler routines).
	MaxConcurrency flowz.Concurrency

	// IgnoreSplitsOrdering specifies that splits can be reduced immediately as they complete,
	// ignoring inPipe.IsSplitsOrdered() to eliminate head-of-line blocking and memory buffering.
	IgnoreSplitsOrdering bool

	// IgnoreElementsOrdering specifies that element ordering within each split is not required by this consumer.
	IgnoreElementsOrdering bool

	// MaxPendingSplits limits the number of completed splits buffered in memory when split ordering is enforced.
	// When pending splits reach this ceiling, backpressure pauses pulling new splits. Defaults to 64 if <= 0.
	MaxPendingSplits int

	// BeginResult initializes the master result object at DAG start.
	BeginResult   func(ctx context.Context) (R, error)
	BeginResultV2 func(ctx context.Context, pipeInfo PipeInfo) (R, Control, error)

	// BeginSlice initializes an isolated accumulator for one split.
	BeginSlice   func(ctx context.Context) (S, error)
	BeginSliceV2 func(ctx context.Context, params SplitParams) (S, error)

	// Consume processes elements of one split into acc using the provided consume reader.
	Consume   func(ctx context.Context, acc S, consume func(elements []T) (int, error)) error
	ConsumeV2 func(ctx context.Context, params SplitParams, acc S, consume func(elements []T) (int, error)) error

	// FinalizeSlice is an optional hook to finalize or post-process acc within the worker goroutine before reduction.
	FinalizeSlice   func(ctx context.Context, acc S) error
	FinalizeSliceV2 func(ctx context.Context, params SplitParams, acc S) error

	// Reduce incrementally folds ready split accumulators into result in sequence order under task synchronization.
	Reduce   func(ctx context.Context, result R, splits []S) error
	ReduceV2 func(ctx context.Context, params PipeParams, result R, splits []S) error

	// FinalizeResult is an optional hook to compute final metrics, flush, or close resources at EOF.
	FinalizeResult   func(ctx context.Context, result R) error
	FinalizeResultV2 func(ctx context.Context, params PipeParams, result R) error
}
