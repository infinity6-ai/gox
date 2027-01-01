package genflowz

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// PipeParams provides pipe-level context and active metadata to generator hooks.
type PipeParams struct {
	// Pipe exposes metadata of this generator pipe stage.
	Pipe flowz.PipeInfo
}

// PipeState encapsulates pipe-level context and shared stage runtime state P.
type PipeState[P any] struct {
	// Params provides read-only pipe identifiers and ordering metadata.
	Params PipeParams

	// State holds the stage-wide shared state initialized in BeginPipe.
	State P
}

// PipeConfig specifies stage-wide configuration overrides and state P returned by BeginPipe.
type PipeConfig[P any] struct {
	// SplitTotal specifies the total split count if known, or an empty optional if unknown.
	SplitTotal optionalz.Optional[int]

	// TotalElements optionally specifies the expected total elements for this generator stream.
	TotalElements optionalz.Optional[int64]

	// TotalWork optionally specifies the expected total work for this generator stream.
	TotalWork optionalz.Optional[int64]

	// SplitsOrdered indicates whether splits emitted by this pipe maintain sequential ordering.
	SplitsOrdered bool

	// SplitsStatic indicates whether all splits emitted by this pipe are static and co-present.
	SplitsStatic bool

	// ElementsOrdered indicates whether elements within each split maintain sequential ordering.
	ElementsOrdered bool

	// State holds the initialized stage-wide state passed to all subsequent hooks.
	State P
}

// SplitState provides split-scoped context and pipe-scoped context.
type SplitState[S, P any] struct {
	// Pipe provides access to stage-wide metadata and shared state P.
	Pipe PipeState[P]

	// Split exposes metadata of the generator split being produced.
	Split flowz.SplitInfo

	// State holds the split-local state initialized in BeginSplits.
	State S
}

// SplitConfig specifies split-scoped configuration overrides and state S returned by BeginSplits.
type SplitConfig[S any] struct {
	// ElementTotal specifies the total element count for this split, or an empty optional if unknown.
	ElementTotal optionalz.Optional[int]

	// State holds the split-local state initialized for this split.
	State S
}

// Options configures the lazy pull-based generator pipe.
type Options[O, S, P any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the element type O is generated.
	Name string

	// BeginPipe initializes stage-wide configuration and shared state P when the pipe is first accessed.
	// If omitted, default configuration is used and P defaults to its zero value.
	BeginPipe func(ctx context.Context) (PipeConfig[P], error)

	// BeginSplits initializes per-split states and metadata for an incoming batch of splits.
	// If omitted, the pipe automatically generates a single split on first read and reaches EOF thereafter.
	BeginSplits func(ctx context.Context, state PipeState[P], out []SplitConfig[S]) (int, error)

	// EmitElements produces elements into out.
	// Returning io.EOF signals that elements for this split are exhausted.
	EmitElements func(ctx context.Context, state SplitState[S, P], out []O) (int, error)

	// EndSplit is an optional hook called when EmitElements returns io.EOF to flush trailing elements.
	// Returning io.EOF signals that all trailing elements have been flushed.
	EndSplit func(ctx context.Context, state SplitState[S, P], out []O) (int, error)

	// CloseSplit is an optional cleanup hook executed unconditionally when split processing finishes (in Split.Close).
	CloseSplit func(ctx context.Context, state SplitState[S, P])

	// ClosePipe is an optional cleanup hook executed unconditionally when all splits have closed after pipe EOF.
	ClosePipe func(ctx context.Context, state PipeState[P])

	// ReadyNewSplits optionally overrides IsReadyNewSplits calculation.
	// If omitted, defaults to:
	//   - 0 if pipe reached EOF or is closed
	//   - (SplitTotal - emittedSplits) if SplitTotal is known
	//   - 1 if still active
	ReadyNewSplits func(state PipeState[P]) int

	// ReadyToRead optionally overrides IsReadyToRead calculation.
	// If omitted, defaults to 0 on EOF, or 1 while active.
	ReadyToRead func(state PipeState[P]) int

	// IsFull optionally overrides IsFull calculation.
	// If omitted, defaults to false (pull generators do not hold internal buffers).
	IsFull func(state PipeState[P]) bool

	// Metrics optionally intercepts and transforms telemetry snapshots.
	// If non-nil, it receives the generated TelemetrySnapshot and returns the modified snapshot.
	Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot
}
