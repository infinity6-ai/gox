package flowztktransformn

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// ReadinessStrategy defines how upstream branch readiness is combined for scheduling.
type ReadinessStrategy int

const (
	// ReadinessAll requires ALL active branches to have ready splits (barrier / co-readiness gate).
	// Essential for Zip, K-Way Merge, and Join operations to prevent worker deadlocks.
	ReadinessAll ReadinessStrategy = iota

	// ReadinessAny requires AT LEAST ONE branch to have ready splits.
	// Used for arbitrated fan-in, multiplexing, and priority stream processing.
	ReadinessAny
)

// PipeParams provides pipe-level context and metadata for all N upstream pipes and the output pipe.
type PipeParams struct {
	// InputPipes exposes metadata of all N upstream pipes feeding into this stage.
	InputPipes []flowz.PipeInfo

	// OutputPipe exposes metadata of this multi-input transform pipe stage.
	OutputPipe flowz.PipeInfo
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

	// SplitsOrdered indicates whether splits emitted by this pipe maintain sequential ordering.
	SplitsOrdered bool

	// SplitsStatic specifies static splits constraint override, or empty optional to preserve upstream.
	SplitsStatic optionalz.Optional[bool]

	// ElementsOrdered indicates whether elements within each split maintain sequential ordering.
	ElementsOrdered bool

	// State holds the initialized stage-wide state passed to all subsequent hooks.
	State P
}

// SplitState provides split-scoped context across all N branches.
type SplitState[I, S, P any] struct {
	// Pipe provides access to stage-wide metadata and shared state P.
	Pipe PipeState[P]

	// InputSplits exposes metadata for each active split across the N branches.
	InputSplits []flowz.SplitInfo

	// OutputSplit exposes metadata of the multi-input transform split being produced.
	OutputSplit flowz.SplitInfo

	// Fetches provides an element fetcher for each of the N input branches.
	// Calling Fetches[k](ctx, out, max) pulls elements from branch k.
	// If branch k has reached EOF, Fetches[k] returns (0, io.EOF).
	Fetches []flowz.Fetch[I]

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

// Options configures the pull-based multi-input transform Pipe.
type Options[I, O, S, P any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the input pipes is generated.
	Name string

	// Readiness governs how the scheduler determines worker demand.
	// Defaults to ReadinessAll (co-readiness gate across all active branches).
	Readiness ReadinessStrategy

	// CustomReadyNewSplits allows custom calculation given the readiness of each branch.
	// If nil, defaults to ReadinessAll (minimum across branches) or ReadinessAny (sum).
	CustomReadyNewSplits func(state PipeState[P], branchReadiness []int) int

	// BeginPipe initializes stage-wide configuration and shared state P when the first split is requested.
	// If omitted, configuration falls back to input pipe metadata and P defaults to its zero value.
	BeginPipe func(ctx context.Context, params PipeParams) (PipeConfig[P], error)

	// BeginSplits initializes per-split states and metadata for an incoming batch of splits across N branches.
	// in[i] contains the SplitInfo for each branch feeding into split i.
	// If omitted, out is populated with zero values of S and ElementTotal defaults to empty.
	BeginSplits func(ctx context.Context, state PipeState[P], in [][]flowz.SplitInfo, out []SplitConfig[S]) (int, error)

	// EmitElements transforms upstream elements from state.Fetches into out.
	// Returning io.EOF signals that upstream elements for this split are exhausted.
	EmitElements func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// EndSplit is an optional hook called when EmitElements returns io.EOF to flush trailing elements.
	// Returning io.EOF signals that all trailing elements have been flushed.
	EndSplit func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// CloseSplit is an optional cleanup hook executed unconditionally when split processing finishes (in Split.Close).
	CloseSplit func(ctx context.Context, state SplitState[I, S, P])

	// ClosePipe is an optional cleanup hook executed unconditionally when the pipe reaches EOF or is closed.
	ClosePipe func(ctx context.Context, state PipeState[P])

	// Metrics optionally intercepts and transforms telemetry snapshots.
	// If non-nil, it receives the upstream TelemetrySnapshot and returns the modified snapshot.
	Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot
	}
