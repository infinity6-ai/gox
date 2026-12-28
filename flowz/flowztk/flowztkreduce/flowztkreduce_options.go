package flowztkreduce

import (
	"errors"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztkreduce: input pipe must not be nil")

	// ErrNilLessFunc is returned when Options.Less is nil.
	ErrNilLessFunc = errors.New("flowztkreduce: Less function is required")

	// ErrNilReduceFunc is returned when Options.Reduce is nil.
	ErrNilReduceFunc = errors.New("flowztkreduce: Reduce function is required")

	// ErrInvalidOptions is returned when configuration options are invalid.
	ErrInvalidOptions = errors.New("flowztkreduce: invalid options")
)

// Options configures the external reduction stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// Less reports whether element a should be ordered before element b.
	// Required.
	Less func(a, b T) bool

	// Equal reports whether element a and element b belong to the same reduction group.
	// Optional. If nil, defaults to strict weak equivalence: !Less(a, b) && !Less(b, a).
	Equal func(a, b T) bool

	// Reduce combines two adjacent equivalent elements into one.
	// Required.
	Reduce func(a, b T) T

	// MaxMemory specifies the maximum byte budget for each chunk in RAM before spilling.
	// If <= 0, defaults to 10MB (10 * 1024 * 1024).
	MaxMemory int64

	// DisableDisk prevents spilling to disk. If data exceeds MaxMemory, staging returns an error.
	DisableDisk bool

	// TempDir specifies the root directory for temporary split files (defaults to os.TempDir()).
	TempDir string

	// Codec serializes and deserializes elements when spilling to disk.
	// If nil, element.DefaultCodec[T]() is used.
	Codec element.Codec[T]

	// BatchSize specifies chunk buffer size for I/O operations. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain and sort splits concurrently.
	// Defaults to unconstrained (deferring to scheduler capacity).
	MaxConcurrency flowz.Concurrency
}
