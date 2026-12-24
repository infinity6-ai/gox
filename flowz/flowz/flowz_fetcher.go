package flowz

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
)

// MemoryFetcher provides an in-memory buffer supporting two-phase peek/discard and read operations.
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
	// FetchFn is called to populate the internal buffer up to targetCount elements.
	FetchFn func(ctx context.Context, targetCount int) error

	// DiscardFn is an optional callback to discard elements from an underlying source when the buffer is exhausted.
	DiscardFn func(n int) (int, error)

	buf         []T
	upstreamEOF bool
}

// NewMemoryFetcher creates a new MemoryFetcher populated via fetchFn.
func NewMemoryFetcher[T any](fetchFn func(ctx context.Context, targetCount int) error) *MemoryFetcher[T] {
	return &MemoryFetcher[T]{
		FetchFn: fetchFn,
	}
}

func (m *MemoryFetcher[T]) fill(ctx context.Context, targetCount int) error {
	if m.FetchFn == nil {
		return nil
	}
	if err := m.FetchFn(ctx, targetCount); err != nil {
		return fmt.Errorf("memory fetcher fetch: %w", err)
	}
	return nil
}

// Peek copies up to len(dst) elements into dst without advancing the read cursor.
func (m *MemoryFetcher[T]) Peek(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	if err := m.fill(ctx, len(dst)); err != nil {
		return 0, err
	}

	n := copy(dst, m.buf)
	if n == 0 && m.upstreamEOF {
		return 0, io.EOF
	}
	return n, nil
}

// Discard advances the read cursor by up to n elements, returning the number of elements discarded.
func (m *MemoryFetcher[T]) Discard(n int) (int, error) {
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

	if m.upstreamEOF {
		return discarded, io.EOF
	}

	if m.DiscardFn != nil {
		d, err := m.DiscardFn(n - discarded)
		return discarded + d, err
	}

	return discarded, nil
}

// Read fills up to len(dst) elements into dst and advances the cursor, returning elements read n.
func (m *MemoryFetcher[T]) Read(ctx context.Context, dst []T) (int, error) {
	n, err := m.Peek(ctx, dst)
	if n > 0 {
		d, dErr := m.Discard(n)
		if dErr != nil {
			return d, dErr
		}
		return d, err
	}
	return 0, err
}

// Append appends items directly to the internal buffer.
func (m *MemoryFetcher[T]) Append(items ...T) {
	m.buf = append(m.buf, items...)
}

// SetEOF signals that upstream has reached end-of-file.
func (m *MemoryFetcher[T]) SetEOF() {
	m.upstreamEOF = true
}

// IsEOF reports whether upstream end-of-file has been reached.
func (m *MemoryFetcher[T]) IsEOF() bool {
	return m.upstreamEOF
}

// Buffered returns the count of items currently buffered in memory.
func (m *MemoryFetcher[T]) Buffered() int {
	return len(m.buf)
}

// Reset clears the internal buffer and upstream EOF state.
func (m *MemoryFetcher[T]) Reset() {
	m.buf = nil
	m.upstreamEOF = false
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
