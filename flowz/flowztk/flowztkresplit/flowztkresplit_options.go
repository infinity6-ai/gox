package flowztkresplit

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// PipeConfig specifies pipe-level configuration overrides for the resplit output pipe.
type PipeConfig struct {
	// SplitsOrdered specifies whether output splits maintain sequential ordering.
	// If unset, defaults to true.
	SplitsOrdered optionalz.Optional[bool]

	// SplitsStatic specifies whether all output splits are static and co-present.
	// If unset, defaults to true.
	SplitsStatic optionalz.Optional[bool]

	// ElementsOrdered specifies whether elements within each output split maintain sequential ordering.
	// If unset, defaults to upstream pipe's IsElementsOrdered.
	ElementsOrdered optionalz.Optional[bool]
}

// SplitConfig specifies split-scoped configuration overrides for input splits.
type SplitConfig struct {
	// IsOrdered indicates whether elements in the split must be consumed in strict sequential order.
	IsOrdered optionalz.Optional[bool]
}

// RouteFunc maps an element from an input split to a target partition bucket index in [0, numSplits).
type RouteFunc[T any] func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error)

// Options configures the resplit task stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// Defaults to "resplit(<input-pipe-name>)".
	Name string

	// BeginPipe initializes pipe-level configuration when the task begins.
	// Optional.
	BeginPipe func(ctx context.Context, pipe flowz.PipeInfo) (PipeConfig, error)

	// BeginSplit is called for each input split before reading and partitioning its elements.
	// Optional.
	BeginSplit func(ctx context.Context, split flowz.SplitInfo) (SplitConfig, error)

	// Route maps each element to a target partition bucket index in [0, numSplits).
	// If nil, defaults to Balance (round-robin distribution).
	Route RouteFunc[T]

	// MaxConcurrency limits how many worker routines can drain and partition input splits in parallel.
	// If <= 0 or null, scales up to available scheduler routines.
	MaxConcurrency flowz.Concurrency

	// BatchSize specifies chunk buffer size when reading elements from input splits.
	// Defaults to 256 if <= 0.
	BatchSize int

	// DropEmptySplits specifies whether partition buckets with zero elements are omitted from emission.
	// Defaults to false so that exactly numSplits splits are produced.
	DropEmptySplits bool
}
