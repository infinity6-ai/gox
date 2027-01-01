package flowz

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/core/element"
)

// MemoryFetcher provides an in-memory lookahead buffer supporting two-phase peek/discard and read operations.
// It mirrors Go's bufio.Reader pattern for typed element slices.
//
// Zero-value declaration is fully supported:
//
//	fetcher := MemoryFetcher[int]{
//	    FetchFn: myFetch,
//	}
//
// Or embedding directly by value into a Split struct:
//
//	type MySplit[T any] struct {
//	    MemoryFetcher[T]
//	    // ...
//	}
type MemoryFetcher[T any] struct {
	// FetchFn pulls up to max elements from an underlying source into out.
	// If out is nil, FetchFn discards up to max elements.
	// If out is non-nil and max > len(out), FetchFn must panic.
	FetchFn Fetch[T]

	buf []T
}

// NewMemoryFetcher creates a new MemoryFetcher populated via fetchFn.
func NewMemoryFetcher[T any](fetchFn Fetch[T]) *MemoryFetcher[T] {
	return &MemoryFetcher[T]{
		FetchFn: fetchFn,
	}
}

// Peek copies up to len(dst) elements into dst without advancing the read cursor.
func (m *MemoryFetcher[T]) Peek(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if m.FetchFn == nil {
		panic("flowz: MemoryFetcher FetchFn cannot be nil")
	}

	for len(m.buf) < len(dst) {
		needed := len(dst) - len(m.buf)
		chunk := make([]T, needed)
		n, err := m.FetchFn(ctx, chunk, needed)
		if n > 0 {
			m.buf = append(m.buf, chunk[:n]...)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("memory fetcher peek: %w", err)
		}
		if n == 0 {
			break
		}
	}

	n := copy(dst, m.buf)
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}

// Read pulls up to max elements into out and advances the cursor, returning elements read n.
// If out is nil, Read discards up to max elements.
// If out is non-nil and max > len(out), Read panics.
func (m *MemoryFetcher[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("memory fetcher read context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: MemoryFetcher Read max exceeds out slice length")
	}

	written := 0

	// 1. Drain pending lookahead buffer if any
	if len(m.buf) > 0 {
		count := min(max, len(m.buf))
		if out != nil {
			copy(out[:count], m.buf[:count])
		}
		written += count
		m.buf = m.buf[count:]
		if len(m.buf) == 0 {
			m.buf = nil
		}
		if written == max {
			return written, nil
		}
	}

	// 2. Fetch remaining directly from FetchFn
	if m.FetchFn == nil {
		panic("flowz: MemoryFetcher FetchFn cannot be nil")
	}

	rem := max - written
	var chunk []T
	if out != nil {
		chunk = out[written:max]
	}
	fetchN, err := m.FetchFn(ctx, chunk, rem)
	written += fetchN
	if out != nil && written > 0 && err == io.EOF {
		return written, nil
	}
	return written, err
}

// ByteSize estimates the memory footprint of buffered items for stage byte budgeting.
func (m *MemoryFetcher[T]) ByteSize() int {
	if len(m.buf) == 0 {
		return 0
	}
	var zero T
	if _, ok := any(zero).(element.Sizer); ok {
		total := 0
		for i := range m.buf {
			total += element.SizeOf(m.buf[i])
		}
		return total
	}
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	return len(m.buf) * sz
}
