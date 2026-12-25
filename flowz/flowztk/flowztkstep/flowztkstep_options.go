// Package flowztkstep provides a pull-based, lazy streaming transform pipe and split decorator
// that executes custom element-level processing and stateful aggregations without background tasks or structs.
package flowztkstep

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// PipeParams provides pipe-level context to worker hooks.
type PipeParams struct {
	Pipe flowz.PipeInfo
}

// SplitParams provides split-scoped and pipe-scoped context to worker hooks.
type SplitParams struct {
	Pipe  PipeParams
	Split flowz.SplitInfo
	Index int
}

// Options configures the lazy pull-based Step transform stage.
type Options[I, O, S any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the upstream pipe is used.
	Name string

	// BeginSplit initializes per-split state S before elements are processed.
	// If nil, S defaults to its zero value.
	BeginSplit func(ctx context.Context, params SplitParams) (S, error)

	// Step pulls batches of I from pull and emits batches of O using emit.
	// This function is required.
	Step func(ctx context.Context, params SplitParams, state S, pull flowz.Fetch[I], emit func(ctx context.Context, batch []O) error) error

	// EndSplit is an optional success-only hook called when the split finishes processing.
	EndSplit func(ctx context.Context, params SplitParams, state S) error

	// CloseSplit is an optional teardown hook called when the split is closed (even on error).
	CloseSplit func(ctx context.Context, params SplitParams, state S)
}
