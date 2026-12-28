// Package flowztkwindow provides stateful, pull-based windowing and aggregation operators for flowz pipelines.
// It allows grouping or reducing stream elements into windows based on count, time, delimiters, or custom predicates
// with zero background goroutines and zero channel buffers.
package flowztkwindow

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Info provides read-only metadata about the active split and pipe.
type Info struct {
	// Split exposes metadata and ordering constraints of the upstream split currently being consumed.
	Split flowz.SplitInfo

	// Pipe exposes metadata and ordering constraints of the upstream pipe feeding into this stage.
	Pipe flowz.PipeInfo
}

// SplitConfig specifies split-scoped configuration overrides returned by BeginSplit.
type SplitConfig struct {
	// ElementTotal specifies the total element count for this split, or an empty optional if unknown.
	ElementTotal optionalz.Optional[int]
}

// Options configures the stateful windowing transform stage.
//
// Type Parameters:
//   - I: Input element type consumed from the upstream pipe.
//   - O: Output element type emitted downstream (e.g. []I for chunked windows, or an aggregated summary).
//   - S: Accumulator state maintained across elements for an active window.
type Options[I, O, S any] struct {
	// Name specifies an optional human-readable identifier for telemetry, logging, and monitoring.
	// If omitted, an automatic name derived from the upstream pipe is generated.
	Name string

	// BatchSize specifies the buffer size used when reading batches of elements from upstream splits.
	// Defaults to 64 if <= 0.
	BatchSize int

	// BeginSplit initializes or resets the accumulator state S and split configuration when a split begins.
	//
	// If nil, S defaults to its zero value and ElementTotal defaults to unknown (optionalz.Empty).
	// Any split or pipe metadata required by AccSplit can be inspected from info and stored in S.
	BeginSplit func(ctx context.Context, info Info) (S, SplitConfig, error)

	// AccSplit processes an incoming element I alongside the current accumulator state S.
	//
	// Return Semantics:
	//   - optionalz.Present(nextState): continues accumulating with nextState.
	//   - optionalz.Empty[S](): signals that the current window has closed. The engine will
	//     emit any returned []O downstream and call BeginSplit to initialize a fresh state for subsequent elements.
	//   - []O: slice of output elements to emit downstream (can be nil/empty, single, or multiple).
	//   - error: any non-nil error halts split execution and propagates downstream.
	AccSplit func(ctx context.Context, info Info, element I, state S) (optionalz.Optional[S], []O, error)

	// EndSplit flushes any remaining buffered items or partial window state when the upstream split reaches io.EOF.
	//
	// If nil, any un-emitted state remaining at EOF is discarded.
	EndSplit func(ctx context.Context, info Info, state S) ([]O, error)

	// CloseSplit performs resource cleanup when the split is closed (e.g. releasing buffers or handles).
	// Executed when the split's Close() method is invoked, even if execution was cancelled or halted by an error.
	//
	// If nil, no additional cleanup is performed.
	CloseSplit func(ctx context.Context, info Info, state S)
}
