package flowz

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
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
	FetchFn func(ctx context.Context, out []T, max int) (int, error)

	buf []T
}

// NewMemoryFetcher creates a new MemoryFetcher populated via fetchFn.
func NewMemoryFetcher[T any](fetchFn func(ctx context.Context, out []T, max int) (int, error)) *MemoryFetcher[T] {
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

// Discard advances the read cursor by up to n elements, returning the number of elements discarded.
func (m *MemoryFetcher[T]) Discard(ctx context.Context, n int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("memory fetcher discard context: %w", err)
	}
	if n <= 0 {
		return 0, nil
	}

	discarded := min(n, len(m.buf))
	m.buf = m.buf[discarded:]
	if len(m.buf) == 0 {
		m.buf = nil
	}

	if discarded == n {
		return discarded, nil
	}

	if m.FetchFn == nil {
		panic("flowz: MemoryFetcher FetchFn cannot be nil")
	}

	rem := n - discarded
	d, err := m.FetchFn(ctx, nil, rem)
	return discarded + d, err
}

// Read fills up to len(dst) elements into dst and advances the cursor, returning elements read n.
func (m *MemoryFetcher[T]) Read(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	written := 0

	// 1. Drain pending lookahead buffer if any
	if len(m.buf) > 0 {
		n := copy(dst, m.buf)
		written += n
		m.buf = m.buf[n:]
		if len(m.buf) == 0 {
			m.buf = nil
		}
		if written == len(dst) {
			return written, nil
		}
	}

	// 2. Fetch remaining directly from FetchFn
	if m.FetchFn == nil {
		panic("flowz: MemoryFetcher FetchFn cannot be nil")
	}

	rem := len(dst) - written
	fetchN, err := m.FetchFn(ctx, dst[written:], rem)
	written += fetchN
	if written > 0 && err == io.EOF {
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
