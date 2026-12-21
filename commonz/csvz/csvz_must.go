package csvz

import (
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/blobz"
	"github.com/infinity6-ai/gox/commonz/errorz"
)

// MustParseReader is like ParseReader but panics if an error occurs.
func MustParseReader[S ~[]E, E any](r io.Reader, v *S, opts Options) {
	errorz.Check(ParseReader(r, v, opts))
}

// MustParseInto is like ParseInto but panics if an error occurs.
func MustParseInto[S ~[]E, E any, I blobz.Data](data I, v *S, opts Options) {
	errorz.Check(ParseInto(data, v, opts))
}

// MustFormatWriter is like FormatWriter but panics if an error occurs.
func MustFormatWriter[S ~[]E, E any](w io.Writer, v S, opts Options) {
	errorz.Check(FormatWriter(w, v, opts))
}

// MustFormat is like Format but panics if an error occurs.
func MustFormat[S ~[]E, E any](v S, opts Options) blobz.Blob {
	res, err := Format(v, opts)
	errorz.Check(err)
	return res
}
