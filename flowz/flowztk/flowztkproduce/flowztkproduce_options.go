// Package flowztkproduce provides a parallel source producer task that unfolds source state into streamed splits.
package flowztkproduce

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Control specifies dynamic buffer, ordering, and concurrency settings for the output pipe.
type Control struct {
	MaxConcurrency   flowz.Concurrency
	MaxPendingSplits int
	SplitsOrdered    bool
	ElementsOrdered  bool
	BufferMinBytes   int64
	BufferMaxBytes   int64
	TotalElements    int64
	TotalWork        int64
}

// PipeParams provides pipe-level context and active controls to producer hooks.
type PipeParams struct {
	Control Control
	Pipe    flowz.PipeInfo
}

// SplitParams provides split-scoped and pipe-scoped context to worker hooks.
type SplitParams struct {
	Pipe  PipeParams
	Index int
}

// Options configures the Producer source stage.
type Options[T any, S any, D any] struct {
	// DefaultControl specifies optional baseline control settings if not overridden in BeginProduce.
	DefaultControl Control

	// BeginProduce initializes the stage-wide master source S and stage controls at DAG start.
	BeginProduce func(ctx context.Context) (S, Control, error)

	// EndProduce is an optional success-only hook called before closing the output pipe at EOF.
	EndProduce func(ctx context.Context, params PipeParams, src S) error

	// DeferProduce is an optional unconditional cleanup hook run in defer during stage finalization.
	DeferProduce func(ctx context.Context, params PipeParams, src S)

	// NextSplit peels off the next split descriptor D from source S under synchronization.
	// Returns an empty optional to signal that all splits are exhausted.
	NextSplit func(ctx context.Context, params PipeParams, src S) (optionalz.Optional[D], error)

	// Produce generates stream elements for descriptor D using the vectorized emit writer.
	Produce func(ctx context.Context, params SplitParams, desc D, emit func(batch []T) error) error

	// EndSplit is an optional success-only post-split worker hook.
	EndSplit func(ctx context.Context, params SplitParams, desc D) error

	// DeferSplit is an optional unconditional cleanup hook run in defer when the split worker finishes.
	DeferSplit func(ctx context.Context, params SplitParams, desc D)
}
