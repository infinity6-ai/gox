package flowziochunk

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// NewReader adapts a Pipe[Chunk] into a continuous pull-based io.ReadCloser.
// Calls to Read() sequentially pull and drain splits from in on demand on the caller's stack.
func NewReader(ctx context.Context, in flowz.Pipe[Chunk]) io.ReadCloser {
	return NewReaderFunc(ctx, in, func(c Chunk) Chunk { return c })
}

// NewSplitReader adapts a single Split[Chunk] into an io.ReadCloser.
// Calls to Read() pull chunks on demand until the split reaches EOF.
func NewSplitReader(ctx context.Context, sp flowz.Split[Chunk]) io.ReadCloser {
	return NewSplitReaderFunc(ctx, sp, func(c Chunk) Chunk { return c })
}

// NewReaderFunc adapts a Pipe of any element type C into an io.ReadCloser using an extractor function.
func NewReaderFunc[C any](ctx context.Context, in flowz.Pipe[C], toChunk func(C) Chunk) io.ReadCloser {
	return &pipeChunkReader[C]{
		ctx:     ctx,
		in:      in,
		toChunk: toChunk,
	}
}

// NewSplitReaderFunc adapts a Split of any element type C into an io.ReadCloser using an extractor function.
func NewSplitReaderFunc[C any](ctx context.Context, sp flowz.Split[C], toChunk func(C) Chunk) io.ReadCloser {
	return &splitChunkReader[C]{
		ctx:     ctx,
		sp:      sp,
		toChunk: toChunk,
	}
}

type splitChunkReader[C any] struct {
	ctx         context.Context
	sp          flowz.Split[C]
	toChunk     func(C) Chunk
	currentData []byte
	hitEOF      bool
	chunkBuf    [1]C
	closed      bool
}

func (r *splitChunkReader[C]) Read(p []byte) (int, error) {
	if r.closed {
		return 0, io.ErrClosedPipe
	}
	if len(p) == 0 {
		return 0, nil
	}

	for len(r.currentData) == 0 {
		if r.hitEOF {
			return 0, io.EOF
		}

		n, err := r.sp.Read(r.ctx, r.chunkBuf[:], 1)
		if err == io.EOF && n == 0 {
			r.hitEOF = true
			return 0, io.EOF
		}
		if err != nil && err != io.EOF {
			return 0, fmt.Errorf("split chunk read: %w", err)
		}
		if n == 0 {
			continue
		}

		c := r.toChunk(r.chunkBuf[0])
		r.currentData = c.Data
		if c.IsLast {
			r.hitEOF = true
		}
	}

	n := copy(p, r.currentData)
	r.currentData = r.currentData[n:]
	return n, nil
}

func (r *splitChunkReader[C]) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	if r.sp != nil {
		return r.sp.Close()
	}
	return nil
}

type pipeChunkReader[C any] struct {
	ctx          context.Context
	in           flowz.Pipe[C]
	toChunk      func(C) Chunk
	activeReader io.ReadCloser
	splitBuf     [1]flowz.Split[C]
	closed       bool
}

func (r *pipeChunkReader[C]) Read(p []byte) (int, error) {
	if r.closed {
		return 0, io.ErrClosedPipe
	}
	if len(p) == 0 {
		return 0, nil
	}

	for {
		if r.activeReader == nil {
			n, err := r.in.ReadSplits(r.ctx, r.splitBuf[:])
			if err == io.EOF && n == 0 {
				return 0, io.EOF
			}
			if err != nil && err != io.EOF {
				return 0, fmt.Errorf("pipe read splits: %w", err)
			}
			if n == 0 {
				continue
			}
			r.activeReader = NewSplitReaderFunc(r.ctx, r.splitBuf[0], r.toChunk)
		}

		n, err := r.activeReader.Read(p)
		if n > 0 {
			if err == io.EOF {
				_ = r.activeReader.Close()
				r.activeReader = nil
				return n, nil
			}
			return n, err
		}
		if err == io.EOF {
			_ = r.activeReader.Close()
			r.activeReader = nil
			continue
		}
		if err != nil {
			return 0, err
		}
	}
}

func (r *pipeChunkReader[C]) Close() error {
	if r.closed {
		return nil
	}
	r.closed = true
	if r.activeReader != nil {
		err := r.activeReader.Close()
		r.activeReader = nil
		return err
	}
	return nil
}
