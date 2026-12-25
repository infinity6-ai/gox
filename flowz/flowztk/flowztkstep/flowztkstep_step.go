package flowztkstep

import (
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Step creates a pull-based Pipe that lazily processes elements from in using opts.
func Step[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	_ = in
	_ = opts
	return nil
}

// Transform is an alias for Step to support stream-transform naming conventions.
func Transform[I, O, S any](in flowz.Pipe[I], opts Options[I, O, S]) flowz.Pipe[O] {
	return Step(in, opts)
}
