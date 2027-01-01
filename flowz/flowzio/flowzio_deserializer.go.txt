package flowzio

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

func bufferedReaderDecorator(r io.Reader) (io.Reader, error) {
	return bufio.NewReaderSize(r, 64*1024), nil
}

// Deserializer manages a Decoder and an ordered chain of ReaderDecorators.
type Deserializer[T any] struct {
	decoder    flowziospec.Decoder[T]
	decorators []flowziospec.ReaderDecorator
}

// Decorate returns a new Deserializer with additional ReaderDecorators appended to the chain.
func (me *Deserializer[T]) Decorate(decorators ...flowziospec.ReaderDecorator) *Deserializer[T] {
	combined := make([]flowziospec.ReaderDecorator, 0, len(me.decorators)+len(decorators))
	combined = append(combined, me.decorators...)
	combined = append(combined, decorators...)
	return &Deserializer[T]{
		decoder:    me.decoder,
		decorators: combined,
	}
}

// Deserial prepares a pull-based StreamDecoder that streams bytes from r through ReaderDecorators
// and parses them via the underlying Decoder.
func (me *Deserializer[T]) Deserial(r io.Reader) (flowziospec.StreamDecoder[T], error) {
	if me == nil || me.decoder == nil {
		return nil, fmt.Errorf("deserializer decoder is nil")
	}
	if r == nil {
		return nil, fmt.Errorf("reader is nil")
	}

	var closers []io.Closer
	cleanup := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i].Close()
		}
	}

	for _, wrap := range me.decorators {
		reader, err := wrap(r)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("decorator failed: %w", err)
		}
		if c, ok := reader.(io.Closer); ok {
			closers = append(closers, c)
		}
		r = reader
	}

	stream, err := me.decoder(r)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("decoder failed: %w", err)
	}

	return &compositeStreamDecoder[T]{
		inner:   stream,
		closers: closers,
	}, nil
}

type compositeStreamDecoder[T any] struct {
	inner   flowziospec.StreamDecoder[T]
	closers []io.Closer
	closed  bool
}

func (c *compositeStreamDecoder[T]) Read(ctx context.Context, values []T) (int, error) {
	if c.closed {
		return 0, io.EOF
	}
	return c.inner.Read(ctx, values)
}

func (c *compositeStreamDecoder[T]) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true

	var firstErr error
	if err := c.inner.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	for i := len(c.closers) - 1; i >= 0; i-- {
		if err := c.closers[i].Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// NewDeserial constructs a Deserializer with decoder and optional ReaderDecorators.
// A buffered reader is placed at the base of the chain for I/O efficiency.
func NewDeserial[T any](decoder flowziospec.Decoder[T], decorators ...flowziospec.ReaderDecorator) *Deserializer[T] {
	if decoder == nil {
		panic("decoder cannot be nil")
	}
	allDecs := make([]flowziospec.ReaderDecorator, 0, len(decorators)+1)
	allDecs = append(allDecs, bufferedReaderDecorator)
	allDecs = append(allDecs, decorators...)
	return &Deserializer[T]{
		decoder:    decoder,
		decorators: allDecs,
	}
}
