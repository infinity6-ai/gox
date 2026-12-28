package flowztkkeyreduce

import (
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
)

// Options configures the flowztkkeyreduce stage.
type Options[K comparable, V any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// LessKey reports whether key a should be ordered before key b.
	// Optional for types satisfying cmp.Ordered (defaults to cmp.Less).
	// Required for custom/non-ordered comparable keys.
	LessKey func(a, b K) bool

	// MaxMemory specifies the maximum byte budget for each chunk in RAM before spilling.
	// If <= 0, defaults to 10MB (10 * 1024 * 1024).
	MaxMemory int64

	// DisableDisk prevents spilling to disk. If data exceeds MaxMemory, staging returns an error.
	DisableDisk bool

	// TempDir specifies the root directory for temporary split files (defaults to os.TempDir()).
	TempDir string

	// Codec serializes and deserializes elements when spilling to disk.
	// If nil, element.DefaultCodec[flowztkkey.KV[K, V]]() is used.
	Codec element.Codec[flowztkkey.KV[K, V]]

	// BatchSize specifies chunk buffer size for I/O operations. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain and sort splits concurrently.
	// Defaults to unconstrained (deferring to scheduler capacity).
	MaxConcurrency flowz.Concurrency
}
