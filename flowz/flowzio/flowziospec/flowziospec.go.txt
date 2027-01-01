package flowziospec

import (
	"context"
	"io"
)

// Source is a pull-based element generator that fills values with up to len(values) items.
// It mirrors io.Reader and flowz.Split[T].Read semantics:
// - Returns n > 0 indicating how many elements were placed into values.
// - Returns io.EOF when the source has no more items (either with n > 0 on final batch or n == 0).
type Source[T any] func(ctx context.Context, values []T) (int, error)

// StreamDecoder reads typed elements from an underlying stream in a pull-based manner.
// Callers must call Close() when decoding finishes to release underlying stream resources.
type StreamDecoder[T any] interface {
	// Read fills values with up to len(values) elements.
	// Returns n > 0 indicating how many elements were placed into values.
	// Returns io.EOF when the stream is exhausted.
	Read(ctx context.Context, values []T) (int, error)

	// Close releases any resources associated with the stream decoder.
	Close() error
}

// Encoder consumes typed elements from source and serializes them as a byte stream to w.
// It returns nil once source returns io.EOF, or an error if serialization/writing fails.
type Encoder[T any] func(ctx context.Context, source Source[T], w io.Writer) error

// Decoder constructs a pull-based StreamDecoder that parses elements of type T from r.
type Decoder[T any] func(r io.Reader) (StreamDecoder[T], error)

// WriterDecorator wraps an io.Writer with streaming transformations (e.g. gzip compression, buffering).
type WriterDecorator func(w io.Writer) (io.WriteCloser, error)

// ReaderDecorator wraps an io.Reader with streaming transformations (e.g. gzip decompression, buffering).
type ReaderDecorator func(r io.Reader) (io.Reader, error)

// Decorator bundles a paired WriterDecorator and ReaderDecorator.
type Decorator struct {
	Writer WriterDecorator
	Reader ReaderDecorator
}

// Coder bundles a paired Encoder and Decoder for a specific data format.
type Coder[T any] struct {
	Encoder Encoder[T]
	Decoder Decoder[T]
}
