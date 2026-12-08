package slicez

import (
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
)

func GetOptional[S ~[]E, E any](s S, n int) optionalz.Optional[E] {
	if len(s) <= n {
		return optionalz.Empty[E]()
	}
	return optionalz.Present(s[n])
}
