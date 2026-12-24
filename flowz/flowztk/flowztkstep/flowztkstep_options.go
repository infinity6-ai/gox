// Package flowztkstep provides a pull-based, lazy streaming transform pipe and split decorator
// that executes custom element-level processing and stateful aggregations without background tasks or structs.
package flowztkstep

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Options configures the pull-based Step transform stage.
type Options[In, Out, S any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the upstream pipe is used.
	Name string

	// Init initializes per-split state S before elements are processed.
	// If nil, S defaults to its zero value.
	Init func(ctx context.Context, split flowz.SplitInfo) (S, error)

	// Step processes a single input element and can emit zero, one, or multiple output elements.
	// This function is required.
	Step func(ctx context.Context, state S, item In, emit func(Out) error) error

	// Flush is called once when the upstream split reaches io.EOF.
	// It allows stateful operators to emit residual elements before split termination.
	Flush func(ctx context.Context, state S, emit func(Out) error) error

	// Close is an optional teardown hook called when the split is closed.
	Close func(ctx context.Context, state S) error
}
