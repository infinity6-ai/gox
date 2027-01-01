// Package flowztktransformv2 provides a lazy, pull-based streaming transform stage
// that wraps an upstream Pipe, lazily decorates splits as they are read, and transforms
// elements on-the-fly without background tasks, worker pools, or channel buffers.
//
// Concurrency Model:
//   - BeginPipe: Executed once, sequentially (via sync.Once), when the first split is requested from the pipe.
//   - BeginSplits: Executed whenever a batch of splits is read from upstream in ReadSplits.
//     If downstream consumers call ReadSplits concurrently, BeginSplits may be invoked concurrently across different batches.
//   - EmitElements: Executed CONCURRENTLY across worker goroutines processing different splits.
//     For a single split, calls are sequential. Shared pipe state P (state.Pipe.State) is shared by all splits
//     and must be safe for concurrent access. Split-local state S (state.State) is isolated to this split.
//   - EndSplit: Executed CONCURRENTLY across worker goroutines as different splits reach upstream EOF.
//   - CloseSplit: Executed CONCURRENTLY across worker goroutines as different splits are closed.
//   - ClosePipe: Executed once, non-concurrently, when the pipe reaches EOF or is closed.
package flowztktransform

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// PipeParams provides pipe-level context and active metadata to reduction and transform hooks.
type PipeParams struct {
	// InputPipe exposes metadata of the upstream pipe feeding into this stage.
	InputPipe flowz.PipeInfo

	// OutputPipe exposes metadata of this transform pipe stage.
	OutputPipe flowz.PipeInfo
}

// PipeState encapsulates pipe-level context and shared stage runtime state P.
// Notice: State is shared across all splits and worker goroutines; access must be synchronized
// if State is mutated during split processing.
type PipeState[P any] struct {
	// Params provides read-only pipe identifiers and ordering metadata.
	Params PipeParams

	// State holds the stage-wide shared state initialized in BeginPipe.
	State P
}

// SplitState provides split-scoped context, pipe-scoped context, and an upstream element fetcher.
type SplitState[I, S, P any] struct {
	// Pipe provides access to stage-wide metadata and shared state P.
	Pipe PipeState[P]

	// InputSplit exposes metadata of the raw upstream split being consumed.
	InputSplit flowz.SplitInfo

	// OutputSplit exposes metadata of the decorated downstream split being produced.
	OutputSplit flowz.SplitInfo

	// Fetch pulls batches of input elements from the upstream split cursor.
	Fetch flowz.Fetch[I]

	// State holds the split-local state initialized in BeginSplits.
	// This state is isolated to the current split and safe from cross-split concurrency.
	State S
}

// PipeConfig specifies stage-wide configuration overrides and state P returned by BeginPipe.
type PipeConfig[P any] struct {
	// SplitTotal specifies the total split count if known, or an empty optional if unknown.
	SplitTotal optionalz.Optional[int]

	// SplitsOrdered indicates whether splits emitted by this pipe maintain sequential ordering.
	SplitsOrdered bool

	// SplitsStatic specifies static splits constraint override, or empty optional to preserve upstream.
	SplitsStatic optionalz.Optional[bool]

	// ElementsOrdered indicates whether elements within each split maintain sequential ordering.
	ElementsOrdered bool

	// State holds the initialized stage-wide state passed to all subsequent hooks.
	State P
}

// SplitConfig specifies split-scoped configuration overrides and state S returned by BeginSplits.
type SplitConfig[S any] struct {
	// ElementTotal specifies the total element count for this split, or an empty optional if unknown.
	ElementTotal optionalz.Optional[int]

	// State holds the split-local state initialized for this split.
	State S
}

// Options configures the lazy pull-based transform v2 stage.
type Options[I, O, S, P any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, a name derived from the upstream pipe is generated.
	Name string

	// BeginPipe initializes stage-wide configuration and shared state P when the first split is requested.
	// If omitted, configuration falls back to upstream pipe metadata and P defaults to its zero value.
	//
	// Concurrency:
	//   - Executed SEQUENTIALLY at most once via sync.Once before any splits are returned by ReadSplits.
	BeginPipe func(ctx context.Context, params PipeParams) (PipeConfig[P], error)

	// BeginSplits initializes per-split states and metadata for an incoming batch of splits read from upstream.
	// If omitted, out is populated with zero values of S and ElementTotal defaults to nil.
	//
	// Concurrency:
	//   - Called when ReadSplits drains a batch of splits from upstream.
	//   - May be called CONCURRENTLY if multiple downstream consumers invoke ReadSplits on this pipe in parallel.
	BeginSplits func(ctx context.Context, state PipeState[P], in []flowz.SplitInfo, out []SplitConfig[S]) (int, error)

	// EmitElements transforms upstream elements into out.
	// It pulls from state.Fetch and writes transformed items directly into out, returning elements produced.
	// Returning io.EOF signals that upstream elements for this split are exhausted.
	//
	// Concurrency:
	//   - CALLED CONCURRENTLY across worker goroutines processing different splits in parallel.
	//   - For any single split, invocations are strictly sequential.
	//   - state.Pipe.State is shared across all splits and must be safe for concurrent access (e.g. read-only or synchronized).
	//   - state.State is private and isolated to the current split.
	EmitElements func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// EndSplit is an optional hook called when state.Fetch returns io.EOF to flush trailing elements.
	// Returning io.EOF signals that all trailing elements have been flushed.
	//
	// Concurrency:
	//   - CALLED CONCURRENTLY across worker goroutines as different splits reach upstream EOF.
	//   - For any single split, it is invoked after EmitElements has finished consuming upstream items.
	//   - state.Pipe.State is shared across all splits and must be safe for concurrent access.
	//   - state.State is private and isolated to the current split.
	EndSplit func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// CloseSplit is an optional cleanup hook executed unconditionally when split processing finishes (in Split.Close).
	//
	// Concurrency:
	//   - CALLED CONCURRENTLY across worker goroutines as different splits are closed.
	//   - For any single split, it is invoked once when split.Close() is called.
	//   - state.Pipe.State is shared across all splits and must be safe for concurrent access.
	//   - state.State is private and isolated to the current split.
	CloseSplit func(ctx context.Context, state SplitState[I, S, P])

	// ClosePipe is an optional cleanup hook executed unconditionally when the pipe reaches EOF or is closed.
	//
	// Concurrency:
	//   - Executed SEQUENTIALLY at most once under pipe mutex synchronization during pipe finalization.
	ClosePipe func(ctx context.Context, state PipeState[P])

	// Metrics optionally intercepts and transforms telemetry snapshots.
	// If non-nil, it receives the upstream TelemetrySnapshot and returns the modified snapshot.
	Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot
}
