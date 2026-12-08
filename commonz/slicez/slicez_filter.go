package slicez

import (
	"fmt"
)

// Update iterates over a slice and applies the function fn to each element, allowing in-place modification.
// If fn returns false for an element, it is removed from the slice (in-place).
// It returns the updated slice, which might be shorter.
// If fn returns an error, processing stops and the error is returned.
func Update[S ~[]I, I any](s S, fn func(i int, v *I) (bool, error)) (S, error) {
	if s == nil {
		return nil, nil
	}
	n := 0
	for i := range s {
		keep, err := fn(i, &s[i])
		if err != nil {
			return nil, fmt.Errorf("update failed at index %d: %w", i, err)
		}
		if keep {
			if n != i {
				s[n] = s[i]
			}
			n++
		}
	}
	var zero I
	for i := n; i < len(s); i++ {
		s[i] = zero
	}
	return s[:n], nil
}

// MustUpdate is like Update but for an update function that cannot error.
// It modifies and filters a slice in-place.
// If fn returns false for an element, it is removed from the slice (in-place).
// It returns the updated slice, which might be shorter.
func MustUpdate[S ~[]I, I any](s S, fn func(i int, v *I) bool) S {
	if s == nil {
		return nil
	}
	n := 0
	for i := range s {
		if fn(i, &s[i]) {
			if n != i {
				s[n] = s[i]
			}
			n++
		}
	}
	var zero I
	for i := n; i < len(s); i++ {
		s[i] = zero
	}
	return s[:n]
}

// Filter filters a slice in-place based on the predicate function fn.
// It returns a sub-slice of the original slice. The elements that are not kept are zeroed out in the original slice.
// If fn returns an error, processing stops and the error is returned.
func Filter[S ~[]I, I any](s S, fn func(i int, v I) (bool, error)) (S, error) {
	if s == nil {
		return nil, nil
	}
	n := 0
	for i, v := range s {
		keep, err := fn(i, v)
		if err != nil {
			return nil, fmt.Errorf("filter failed at index %d: %w", i, err)
		}
		if keep {
			s[n] = v
			n++
		}
	}
	var zero I
	for i := n; i < len(s); i++ {
		s[i] = zero
	}
	return s[:n], nil
}

// MustFilter is like Filter but panics if the predicate function returns an error.
// It filters the slice in-place.
func MustFilter[S ~[]I, I any](s S, fn func(i int, v I) bool) S {
	if s == nil {
		return nil
	}
	n := 0
	for i, v := range s {
		if fn(i, v) {
			s[n] = v
			n++
		}
	}
	var zero I
	for i := n; i < len(s); i++ {
		s[i] = zero
	}
	return s[:n]
}
