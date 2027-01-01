package flowzio

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

type flushWriteCloser struct {
	bw *bufio.Writer
	c  io.Closer
}

func (f *flushWriteCloser) Write(p []byte) (int, error) {
	return f.bw.Write(p)
}

func (f *flushWriteCloser) Close() error {
	if err := f.bw.Flush(); err != nil {
		if f.c != nil {
			_ = f.c.Close()
		}
		return fmt.Errorf("flush failed: %w", err)
	}
	if f.c != nil {
		return f.c.Close()
	}
	return nil
}

func bufferedWriterDecorator(w io.Writer) (io.WriteCloser, error) {
	bw := bufio.NewWriterSize(w, 64*1024)
	c, _ := w.(io.Closer)
	return &flushWriteCloser{bw: bw, c: c}, nil
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }

// Serializer manages an Encoder and an ordered chain of WriterDecorators.
type Serializer[T any] struct {
	encoder    flowziospec.Encoder[T]
	decorators []flowziospec.WriterDecorator
}

// Decorate returns a new Serializer with additional WriterDecorators appended to the chain.
func (me *Serializer[T]) Decorate(decorators ...flowziospec.WriterDecorator) *Serializer[T] {
	combined := make([]flowziospec.WriterDecorator, 0, len(me.decorators)+len(decorators))
	combined = append(combined, me.decorators...)
	combined = append(combined, decorators...)
	return &Serializer[T]{
		encoder:    me.encoder,
		decorators: combined,
	}
}

// Serial consumes elements from source, streams them through the encoder and decorators, and writes to w.
func (me *Serializer[T]) Serial(ctx context.Context, source flowziospec.Source[T], w io.Writer) error {
	if me == nil || me.encoder == nil {
		return fmt.Errorf("serializer encoder is nil")
	}
	if source == nil {
		return fmt.Errorf("source is nil")
	}
	if w == nil {
		return fmt.Errorf("writer is nil")
	}

	wc, ok := w.(io.WriteCloser)
	if !ok {
		wc = nopWriteCloser{Writer: w}
	}

	dfz := deferz.New(ctx)
	defer dfz.Close()

	var closers []io.Closer
	for _, wrap := range me.decorators {
		writer, err := wrap(wc)
		if err != nil {
			return fmt.Errorf("decorator failed: %w", err)
		}
		closers = append(closers, writer)
		dfz.AddCloserS(writer)
		wc = writer
	}

	if err := me.encoder(ctx, source, wc); err != nil {
		return fmt.Errorf("encoder failed: %w", err)
	}

	dfz.Clean()
	for i := len(closers) - 1; i >= 0; i-- {
		c := closers[i]
		if err := c.Close(); err != nil {
			return fmt.Errorf("closing stream failed: %w", err)
		}
	}
	return nil
}

// NewSerial constructs a Serializer with encoder and optional WriterDecorators.
// A buffered writer is placed at the base of the chain for I/O efficiency.
func NewSerial[T any](encoder flowziospec.Encoder[T], decorators ...flowziospec.WriterDecorator) *Serializer[T] {
	if encoder == nil {
		panic("encoder cannot be nil")
	}
	allDecs := make([]flowziospec.WriterDecorator, 0, len(decorators)+1)
	allDecs = append(allDecs, bufferedWriterDecorator)
	allDecs = append(allDecs, decorators...)
	return &Serializer[T]{
		encoder:    encoder,
		decorators: allDecs,
	}
}
