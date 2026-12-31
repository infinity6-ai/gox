// Package flowztkzipsplit provides pull-based lockstep stream zipping across split boundaries.
// It coordinates N input pipes split-by-split and element-by-element, supporting longest termination,
// size-enforced early stopping or nil-padding, and lifecycle hooks with zero background goroutines.
package flowztkzipsplit

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// PipeConfig specifies stage-wide configuration pre-computed with defaults and mutable in BeginPipe.
type PipeConfig struct {
	// Name specifies the human-readable identifier for telemetry, logging, and monitoring.
	Name string

	// SplitTotal specifies the total split count if known, or an empty optional if unknown.
	// If set to a defined count N, the pipe enforces exactly N splits (stopping early or padding with nil splits).
	SplitTotal optionalz.Optional[int]

	// SplitOrdered indicates whether splits emitted by this pipe maintain sequential ordering.
	SplitOrdered bool

	// ElementOrdered indicates whether elements within each split maintain sequential ordering.
	ElementOrdered bool
}

// SplitConfig specifies split-scoped configuration pre-computed with defaults and mutable in BeginSplit.
type SplitConfig struct {
	// ElementOrdered indicates whether elements within this split maintain sequential ordering.
	ElementOrdered bool

	// ElementTotal specifies the total element count for this split, or an empty optional if unknown.
	// If set to a defined count N, the split enforces exactly N elements (stopping early or padding with nil elements).
	ElementTotal optionalz.Optional[int]
}

// Options configures the pull-based ZipSplit transform Pipe.
type Options[I, O any] struct {
	// BatchSize specifies the buffer size used when reading batches of elements from upstream splits.
	// Defaults to 64 if <= 0.
	BatchSize int

	// BeginPipe initializes or customizes stage-wide configuration when the pipe begins.
	// pipeInfos contains metadata for each upstream input pipe.
	// cfg arrives pre-populated with calculated defaults (max split total, AND of ordering flags).
	BeginPipe func(ctx context.Context, pipeInfos []flowz.PipeInfo, cfg *PipeConfig) error

	// BeginSplit initializes or customizes per-split configuration when a paired split begins.
	// splitInfos contains metadata for each branch feeding into this split (nil if branch reached EOF).
	// cfg arrives pre-populated with calculated defaults (max element total, pipe element ordering).
	BeginSplit func(ctx context.Context, splitInfos []flowz.SplitInfo, cfg *SplitConfig) error

	// Element combines elements across the input splits.
	// elements[k] is nil if branch k has exhausted its split or pipe.
	Element func(ctx context.Context, elements []*I) (O, error)

	// EndSplit is an optional hook invoked when input splits have finished emitting.
	// Any returned elements are flushed downstream before the split closes.
	EndSplit func(ctx context.Context, splitInfos []flowz.SplitInfo) ([]O, error)

	// CloseSplit is an optional cleanup hook executed unconditionally when the split is closed.
	CloseSplit func(ctx context.Context, splitInfos []flowz.SplitInfo)

	// EndPipe is an optional hook invoked when all splits have finished emitting, before the pipe reaches EOF.
	EndPipe func(ctx context.Context, pipeInfos []flowz.PipeInfo) error

	// ClosePipe is an optional cleanup hook executed unconditionally when the pipe reaches EOF or is closed.
	ClosePipe func(ctx context.Context, pipeInfos []flowz.PipeInfo)
}
