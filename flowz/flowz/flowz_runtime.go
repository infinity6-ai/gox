package flowz

import (
	"context"
)

// Runtime encapsulates in-flight execution context and telemetry hooks for fast, non-blocking pipeline queries.
type Runtime struct {
	ctx context.Context
}

// RuntimeFrom constructs a new Runtime handle wrapping ctx.
// It panics if ctx is nil.
func RuntimeFrom(ctx context.Context) Runtime {
	if ctx == nil {
		panic("flowz: context cannot be nil")
	}
	return Runtime{ctx: ctx}
}

// Context returns the underlying context.Context.
// It panics if the Runtime is an uninitialized zero-value with a nil context.
func (r Runtime) Context() context.Context {
	if r.ctx == nil {
		panic("flowz: runtime context cannot be nil")
	}
	return r.ctx
}
