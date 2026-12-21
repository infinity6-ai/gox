package csvz

import (
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/blobz"
	"github.com/infinity6-ai/gox/commonz/errorz"
)

// MustParse is like Parse but panics if an error occurs.
func MustParse[T any](r io.Reader, opts Options, fn func(v T) (bool, error)) {
	errorz.Check(Parse[T](r, opts, fn))
}

// MustParseInto is like ParseInto but panics if an error occurs.
func MustParseInto[T any](r io.Reader, v *[]T, opts Options) int {
	count, err := ParseInto[T](r, v, opts)
	errorz.Check(err)
	return count
}

// MustParseData is like ParseData but panics if an error occurs.
func MustParseData[T any, I blobz.Data](data I, opts Options, fn func(v T) (bool, error)) {
	errorz.Check(ParseData[T](data, opts, fn))
}

// MustParseDataInto is like ParseDataInto but panics if an error occurs.
func MustParseDataInto[T any, I blobz.Data](data I, v *[]T, opts Options) int {
	count, err := ParseDataInto[T](data, v, opts)
	errorz.Check(err)
	return count
}

// MustFormatStream is like FormatStream but panics if an error occurs.
func MustFormatStream[T any](w io.Writer, opts Options, fn func() (T, bool, error)) {
	errorz.Check(FormatStream(w, opts, fn))
}

// MustFormatReader is like FormatReader but panics if an error occurs.
func MustFormatReader[T any](opts Options, fn func() (T, bool, error), consumer func(r io.Reader) error) {
	errorz.Check(FormatReader(opts, fn, consumer))
}

// MustFormatWriter is like FormatWriter but panics if an error occurs.
func MustFormatWriter[T any](w io.Writer, v []T, opts Options) {
	errorz.Check(FormatWriter(w, v, opts))
}

// MustFormat is like Format but panics if an error occurs.
func MustFormat[T any](v []T, opts Options) blobz.Blob {
	res, err := Format(v, opts)
	errorz.Check(err)
	return res
}
