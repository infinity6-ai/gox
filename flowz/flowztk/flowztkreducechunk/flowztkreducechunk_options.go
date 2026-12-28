package flowztkreducechunk

import (
	"errors"
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztkreducechunk: input pipe must not be nil")

	// ErrNilLessFunc is returned when Options.Less is nil.
	ErrNilLessFunc = errors.New("flowztkreducechunk: Less function is required")

	// ErrNilReduceFunc is returned when Options.Reduce is nil.
	ErrNilReduceFunc = errors.New("flowztkreducechunk: Reduce function is required")

	// ErrInvalidOptions is returned when configuration values are invalid.
	ErrInvalidOptions = errors.New("flowztkreducechunk: invalid options")
)

// Options configures the flowztkreducechunk stage.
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

	// MaxMemory specifies the maximum byte budget for each chunk in RAM before sorting and reducing.
	// If <= 0, defaults to 10MB (10 * 1024 * 1024).
	MaxMemory int64

	// BatchSize specifies chunk size pulled from upstream when refilling.
	// Defaults to 256 if <= 0.
	BatchSize int

	// Concurrency hints how many splits downstream workers can process in parallel.
	// Defaults to 4 if <= 0.
	Concurrency int
}
