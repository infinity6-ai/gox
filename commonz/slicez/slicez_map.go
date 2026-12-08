package slicez

import (
	"fmt"
)

// Map transforms a slice of type I to a slice of type O using the mapping function fn.
// The function fn can also filter elements. If fn returns false for an element, it is not included in the result.
// If fn returns an error, processing stops and the error is returned.
func Map[I any, O any](s []I, fn func(i int, v I) (O, bool, error)) ([]O, error) {
	if s == nil {
		return nil, nil
	}
	res := make([]O, 0, len(s))
	for i, v := range s {
		newVal, keep, err := fn(i, v)
		if err != nil {
			return nil, fmt.Errorf("map failed at index %d: %w", i, err)
		}
		if keep {
			res = append(res, newVal)
		}
	}
	return res, nil
}

// MustMap is like Map but panics if the mapping function returns an error.
// The function fn can also filter elements. If fn returns false for an element, it is not included in the result.
func MustMap[I any, O any](s []I, fn func(i int, v I) (O, bool)) []O {
	if s == nil {
		return nil
	}
	res := make([]O, 0, len(s))
	for i, v := range s {
		if newVal, keep := fn(i, v); keep {
			res = append(res, newVal)
		}
	}
	return res
}
