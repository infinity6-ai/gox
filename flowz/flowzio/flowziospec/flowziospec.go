package flowziospec

import (
	"context"
	"io"
	"strconv"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
)

// ErrStop signals that a consumer has requested early termination of stream reading.
// It carries Written indicating how many items were committed before stopping.
type ErrStop struct {
	Written optionalz.Optional[int]
}

func (e *ErrStop) Error() string {
	if e == nil || !e.Written.IsPresent() {
		return "stop without written"
	}
	return "stop at " + strconv.Itoa(e.Written.Must())
}

// Source is a pull-based element generator that fills values with up to len(values) items.
// It mirrors io.Reader and flowz.Split[T].Read semantics:
// - Returns n > 0 indicating how many elements were placed into values.
// - Returns io.EOF when the source has no more items (either with n > 0 on final batch or n == 0).
type Source[T any] func(ctx context.Context, values []T) (int, error)

// Sink is a push-based element consumer callback that accepts one or more values.
// To signal early termination (e.g. limit reached), the sink returns an *ErrStop.
// Any other non-nil error indicates an unrecoverable failure and halts decoding.
type Sink[T any] func(ctx context.Context, values ...T) error

// Encoder consumes typed elements from source and serializes them as a byte stream to w.
// It returns nil once source returns io.EOF, or an error if serialization/writing fails.
type Encoder[T any] func(ctx context.Context, source Source[T], w io.Writer) error

// Decoder parses typed elements from r and delivers them downstream to sink.
// It stops when r reaches io.EOF, context is cancelled, or sink returns an error (including *ErrStop).
type Decoder[T any] func(ctx context.Context, r io.Reader, sink Sink[T]) error

// WriterDecorator wraps an io.Writer with streaming transformations (e.g. gzip compression, buffering).
type WriterDecorator func(w io.Writer) (io.WriteCloser, error)

// ReaderDecorator wraps an io.Reader with streaming transformations (e.g. gzip decompression, buffering).
type ReaderDecorator func(r io.Reader) (io.Reader, error)

type Decorator struct {
	Writer WriterDecorator
	Reader ReaderDecorator
}

type Coder[T any] struct {
	Encoder Encoder[T]
	Decoder Decoder[T]
}
