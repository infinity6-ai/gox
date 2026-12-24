// Package flowztkstep provides a pull-based, lazy streaming transform pipe and split decorator
// that executes custom element-level processing and stateful aggregations without background tasks or structs.
package flowztkstep

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// EmitFn emits a transformed element to the downstream consumer.
type EmitFn[T any] func(item T) error

// StepFn processes a single input element and can emit zero, one, or multiple output elements.
type StepFn[In, Out, S any] func(ctx context.Context, state S, item In, emit EmitFn[Out]) error

// FlushFn is an optional hook called once when the upstream split reaches io.EOF,
// allowing stateful operators (e.g. window sums, trailing counts) to emit residual elements.
type FlushFn[Out, S any] func(ctx context.Context, state S, emit EmitFn[Out]) error

// InitFn initializes per-split state S before elements are processed.
type InitFn[S any] func(ctx context.Context, split flowz.SplitInfo) (S, error)

// CloseFn is an optional teardown hook invoked when the split is closed.
type CloseFn[S any] func(ctx context.Context, state S) error

// Options configures the pull-based Step transform stage.
type Options[In, Out, S any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the upstream pipe is used.
	Name string

	// Init initializes per-split state S before elements are processed.
	// If nil, S defaults to its zero value.
	Init InitFn[S]

	// Step processes a single input element and can emit zero, one, or multiple output elements.
	// This function is required.
	Step StepFn[In, Out, S]

	// Flush is called once when the upstream split reaches io.EOF.
	// It allows stateful operators to emit residual elements before split termination.
	Flush FlushFn[Out, S]

	// Close is an optional teardown hook called when the split is closed.
	Close CloseFn[S]
}
