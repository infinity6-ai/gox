package flowztkkeyreducechunk

// Options configures the flowztkkeyreducechunk stage.
type Options[K comparable, V any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// LessKey reports whether key a should be ordered before key b.
	// Optional for types satisfying cmp.Ordered (defaults to cmp.Less).
	// Required for custom/non-ordered comparable keys.
	LessKey func(a, b K) bool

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
