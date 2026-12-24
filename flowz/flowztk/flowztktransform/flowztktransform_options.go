// Package flowztktransform provides an active parallel transform task that consumes splits
// from an upstream Pipe, transforms them concurrently, and emits splits into an asynchronous,
// backpressured output Pipe.
package flowztktransform

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Control specifies dynamic buffer, ordering, and concurrency settings for the transform stage.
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

// PipeParams provides pipe-level context and active controls to transform hooks.
type PipeParams struct {
	Control Control
	InPipe  flowz.PipeInfo
	OutPipe flowz.PipeInfo
}

// SplitParams provides split-scoped and pipe-scoped context to worker hooks.
type SplitParams struct {
	Pipe  PipeParams
	Index int
	Split flowz.SplitInfo
}

// Options configures the Transform stage.
type Options[In any, Out any, S any] struct {
	// DefaultControl specifies optional baseline control settings if not overridden in BeginTransform.
	DefaultControl Control

	// BeginTransform is an optional hook to initialize stage-wide state S and controls at DAG start.
	// If nil, state defaults to zero value of S and DefaultControl is used.
	BeginTransform func(ctx context.Context, in flowz.PipeInfo) (S, Control, error)

	// EndTransform is an optional success-only hook called at EOF under task synchronization before stage completion.
	EndTransform func(ctx context.Context, params PipeParams, state S) error

	// DeferTransform is an optional unconditional cleanup hook run in defer during stage finalization.
	DeferTransform func(ctx context.Context, params PipeParams, state S)

	// BeginSplit is an optional hook called before processing a split.
	BeginSplit func(ctx context.Context, params SplitParams, state S) error

	// Transform processes elements of one split using the consume reader and emits elements using the emit writer.
	// It is called concurrently per split across worker goroutines.
	Transform func(
		ctx context.Context,
		params SplitParams,
		state S,
		consume func(elements []In) (int, error),
		emit func(batch []Out) error,
	) error

	// EndSplit is an optional success-only hook to finalize per-split work before resequencing and emission.
	EndSplit func(ctx context.Context, params SplitParams, state S) error

	// DeferSplit is an optional unconditional cleanup hook run in defer when the split worker finishes.
	DeferSplit func(ctx context.Context, params SplitParams, state S)
}
