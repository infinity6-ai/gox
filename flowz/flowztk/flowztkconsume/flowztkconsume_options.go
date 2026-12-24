// Package flowztkconsume provides a parallel terminal consumer task that accumulates per-split state and incrementally reduces splits into a final result.
package flowztkconsume

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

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
	Pipe    flowz.PipeInfo
}

// SplitParams provides split-scoped and pipe-scoped context to worker hooks.
type SplitParams struct {
	Pipe  PipeParams
	Split flowz.SplitInfo
}

// Options configures the Consumer terminal stage.
type Options[T any, S any, R any] struct {
	// DefaultControl specifies optional baseline control settings if not overridden in BeginResult.
	DefaultControl Control

	// BeginResult initializes the master result object and stage controls at DAG start.
	BeginResult func(ctx context.Context, pipe flowz.PipeInfo) (R, Control, error)

	// EndResult is an optional success-only hook called at EOF under task synchronization before stage completion.
	EndResult func(ctx context.Context, params PipeParams, result R) error

	// DeferResult is an optional unconditional cleanup hook run in defer during stage finalization.
	DeferResult func(ctx context.Context, params PipeParams, result R)

	// BeginSplit initializes an isolated accumulator for one split.
	BeginSplit func(ctx context.Context, params SplitParams) (S, error)

	// Consume processes elements of one split into acc using the provided consume reader.
	Consume func(ctx context.Context, params SplitParams, acc S, consume func(elements []T) (int, error)) error

	// EndSplit is an optional success-only hook to seal or post-process acc within the worker goroutine before reduction.
	EndSplit func(ctx context.Context, params SplitParams, acc S) error

	// DeferSplit is an optional unconditional cleanup hook run in defer when the split worker finishes.
	DeferSplit func(ctx context.Context, params SplitParams, acc S)

	// Reduce incrementally folds ready split accumulators into result in sequence order under task synchronization.
	Reduce func(ctx context.Context, params PipeParams, result R, splits []S) error
}
