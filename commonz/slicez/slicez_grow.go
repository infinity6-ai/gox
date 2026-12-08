package slicez

func GrowAndSet[S ~[]E, E any](s S, n int, element E) S {
	ret := GrowLenTo(s, n+1)
	ret[n] = element
	return ret
}

// GrowLenBy grows the length of the slice by n.
// It panics if n is negative.
func GrowLenBy[S ~[]E, E any](s S, n int) S {
	if n < 0 {
		panic("n must be non-negative")
	}
	if n == 0 {
		return s
	}
	return SetLen(s, len(s)+n)
}

// GrowLenTo grows the length of the slice to n.
// If the slice length is already n or greater, it's a no-op.
func GrowLenTo[S ~[]E, E any](s S, n int) S {
	if len(s) >= n {
		return s
	}
	return SetLen(s, n)
}

// SetLen sets the length of a slice to n.
// If n is smaller than the slice's current length, the slice is truncated.
// If n is larger than the slice's current capacity, a new underlying array is allocated.
// It panics if n is negative.
func SetLen[S ~[]E, E any](s S, n int) S {
	if n < 0 {
		panic("len must be non-negative")
	}
	if cap(s) >= n {
		return s[:n]
	}
	newS := make(S, n)
	copy(newS, s)
	return newS
}
