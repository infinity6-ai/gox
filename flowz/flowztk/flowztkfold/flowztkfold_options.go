// Package flowztkfold provides an active global aggregation and reduction task
// that drains upstream splits, accumulates state, and emits reshaped splits downstream.
package flowztkfold

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Control specifies runtime execution and backpressure parameters for the fold stage.
type Control struct {
	MaxConcurrency         flowz.Concurrency
	MaxPendingSplits       int
	IgnoreSplitsOrdering   bool
	IgnoreElementsOrdering bool
	SplitsOrdered          bool
	ElementsOrdered        bool
	BufferMinBytes         int64
	BufferMaxBytes         int64
	TotalElements          int64
	TotalWork              int64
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
	Index int
}

// Options configures an active global aggregation stage that folds an entire stream into R,
// then emits one or more output splits.
type Options[I, S, R, O any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the upstream pipe is used.
	Name string

	// DefaultControl specifies optional baseline control settings if not overridden in BeginResult.
	DefaultControl Control

	// BeginResult initializes the master accumulator R and stage controls before any worker is dispatched.
	BeginResult func(ctx context.Context, pipe flowz.PipeInfo) (R, Control, error)

	// EndResult is an optional success-only hook called at EOF under task synchronization before stage completion.
	EndResult func(ctx context.Context, params PipeParams, result R) error

	// DeferResult is an optional unconditional cleanup hook run in defer during stage finalization.
	DeferResult func(ctx context.Context, params PipeParams, result R)

	// BeginSplit creates an isolated split accumulator S for one worker split.
	BeginSplit func(ctx context.Context, params SplitParams) (S, error)

	// Consume processes elements of one split into acc using the provided consume fetcher.
	Consume func(ctx context.Context, params SplitParams, acc S, consume flowz.Fetch[I]) error

	// EndSplit is an optional success-only hook to finalize acc within the worker goroutine before reduction.
	EndSplit func(ctx context.Context, params SplitParams, acc S) error

	// DeferSplit is an optional unconditional cleanup hook run in defer when the split worker finishes.
	DeferSplit func(ctx context.Context, params SplitParams, acc S)

	// Reduce incrementally merges ready split accumulators into master result R under task synchronization.
	Reduce func(ctx context.Context, params PipeParams, result R, splits []S) error

	// EmitSplits is called once during finalization: slices master result R into output splits pushed to emitSplit.
	EmitSplits func(ctx context.Context, params PipeParams, result R, emitSplit func(flowz.Split[O]) error) error
}
