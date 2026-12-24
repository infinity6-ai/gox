// Package flowztkproduce provides a parallel source producer task that unfolds source state into streamed splits.
package flowztkproduce

import (
	"context"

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

	// NextSplit peels off the next split descriptor D from source S under synchronization.
	// Returns (desc, true, nil) on next work unit, or (zero, false, nil) when all splits are exhausted.
	NextSplit func(ctx context.Context, params PipeParams, src S) (D, bool, error)

	// Produce generates stream elements for descriptor D using the vectorized emit writer.
	Produce func(ctx context.Context, params SplitParams, src S, desc D, emit func(batch []T) error) error

	// FinalizeSplit is an optional post-split worker hook.
	FinalizeSplit func(ctx context.Context, params SplitParams, src S, desc D) error

	// FinalizeProduce tears down the master source S before closing the output pipe at EOF.
	FinalizeProduce func(ctx context.Context, params PipeParams, src S) error
}
