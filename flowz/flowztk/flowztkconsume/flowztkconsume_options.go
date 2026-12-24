// Package flowztkconsume provides a parallel terminal consumer task that accumulates per-split state and incrementally reduces splits into a final result.
package flowztkconsume

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// PipeInfo provides read-only structural metadata about the upstream Pipe.
type PipeInfo interface {
	Name() string
	SplitCount() (int, bool)
	IsSplitsOrdered() bool
	IsElementsOrdered() bool
}

// SplitInfo provides read-only metadata about the currently claimed Split.
type SplitInfo interface {
	Len() (int, bool)
	IsOrdered() bool
}

// Control specifies runtime execution and backpressure parameters for the stage.
type Control struct {
	MaxConcurrency         flowz.Concurrency
	MaxPendingSplits       int
	IgnoreSplitsOrdering   bool
	IgnoreElementsOrdering bool
}

// PipeParams provides pipe-level context and active controls to reduction hooks.
type PipeParams struct {
	Control Control
	Pipe    PipeInfo
}

// SplitParams provides split-scoped and pipe-scoped context to worker hooks.
type SplitParams struct {
	Pipe  PipeParams
	Split SplitInfo
}

// Options configures the Consumer terminal stage.
type Options[T any, S any, R any] struct {
	// DefaultControl specifies optional baseline control settings if not overridden in BeginResult.
	DefaultControl Control

	// BeginResult initializes the master result object and stage controls at DAG start.
	BeginResult func(ctx context.Context, pipe PipeInfo) (R, Control, error)

	// BeginSlice initializes an isolated accumulator for one split.
	BeginSlice func(ctx context.Context, params SplitParams) (S, error)

	// Consume processes elements of one split into acc using the provided consume reader.
	Consume func(ctx context.Context, params SplitParams, acc S, consume func(elements []T) (int, error)) error

	// FinalizeSlice is an optional hook to finalize or post-process acc within the worker goroutine before reduction.
	FinalizeSlice func(ctx context.Context, params SplitParams, acc S) error

	// Reduce incrementally folds ready split accumulators into result in sequence order under task synchronization.
	Reduce func(ctx context.Context, params PipeParams, result R, splits []S) error

	// FinalizeResult is an optional hook to compute final metrics, flush, or close resources at EOF.
	FinalizeResult func(ctx context.Context, params PipeParams, result R) error
}
