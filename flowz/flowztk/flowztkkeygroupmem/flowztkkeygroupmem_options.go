package flowztkkeygroupmem

import "github.com/infinity6-ai/gox/flowz/flowz"

// Options configures the in-memory keyed grouping and reduction stages.
type Options struct {
	// BatchSize specifies the maximum elements packed into a single emitted split. Defaults to 100 if <= 0.
	BatchSize int

	// MaxConcurrency specifies maximum worker routines for parallel split processing.
	// A value <= 0 represents unconstrained concurrency (scaling up to available scheduler routines).
	MaxConcurrency flowz.Concurrency

	// BufferMinBytes sets the minimum memory ceiling for the output buffer. Defaults to 64KB if <= 0.
	BufferMinBytes int64

	// BufferMaxBytes sets the maximum memory ceiling for the output buffer. Defaults to 10MB if <= 0.
	BufferMaxBytes int64
}
