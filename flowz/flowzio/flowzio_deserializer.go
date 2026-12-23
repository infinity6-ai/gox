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

// Deserial streams bytes from r through ReaderDecorators, parses them via decoder, and pushes items to sink.
func (me *Deserializer[T]) Deserial(ctx context.Context, r io.Reader, sink flowziospec.Sink[T]) error {
	if me == nil || me.decoder == nil {
		return fmt.Errorf("deserializer decoder is nil")
	}
	if sink == nil {
		return fmt.Errorf("sink is nil")
	}
	if r == nil {
		return fmt.Errorf("reader is nil")
	}

	var closers []io.Closer
	for _, wrap := range me.decorators {
		reader, err := wrap(r)
		if err != nil {
			for i := len(closers) - 1; i >= 0; i-- {
				_ = closers[i].Close()
			}
			return fmt.Errorf("decorator failed: %w", err)
		}
		if c, ok := reader.(io.Closer); ok {
			closers = append(closers, c)
		}
		r = reader
	}

	defer func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i].Close()
		}
	}()

	if err := me.decoder(ctx, r, sink); err != nil {
		return fmt.Errorf("decoder failed: %w", err)
	}
	return nil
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
