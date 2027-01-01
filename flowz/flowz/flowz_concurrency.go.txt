package flowz

import (
	"strconv"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
)

// Concurrency represents an optional stage concurrency ceiling.
// A value <= 0 represents unconstrained concurrency (deferring to scheduler capacity).
type Concurrency int

// IsNull reports whether concurrency was left unspecified or unconstrained (<= 0).
func (c Concurrency) IsNull() bool {
	return c <= 0
}

// Optional returns an optionalz.Optional[int] representation of the concurrency limit.
func (c Concurrency) Optional() optionalz.Optional[int] {
	if c <= 0 {
		return optionalz.Empty[int]()
	}
	return optionalz.Present(int(c))
}

// Get resolves the effective concurrency clamped between [minVal, maxVal].
// If c is unconstrained (IsNull() == true), it yields maxVal (bounded below by minVal).
// If c is constrained (> 0), it yields min(int(c), maxVal), bounded below by minVal.
// If maxVal <= 0, it returns 0.
func (c Concurrency) Get(minVal, maxVal int) int {
	if maxVal <= 0 {
		return 0
	}
	target := maxVal
	if c > 0 && int(c) < target {
		target = int(c)
	}
	if target < minVal {
		target = minVal
	}
	return target
}

// String returns a human-readable representation for telemetry, logging, and inspection.
func (c Concurrency) String() string {
	if c <= 0 {
		return "unconstrained"
	}
	return strconv.Itoa(int(c))
}
