package must

import "github.com/infinity6-ai/gox/commonz/errorz"

// Must returns val if err is nil, or panics with err.
func Must[T any](val T, err error) T {
	Check(err)
	return val
}

// Check panics with err if err is non-nil.
func Check(err error) {
	errorz.Check(err)
}
