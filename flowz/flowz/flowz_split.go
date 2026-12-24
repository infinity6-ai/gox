package flowz

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/element"
)

// sliceSplit implements Split[T] backed by an in-memory slice.
type sliceSplit[T any] struct {
	mu      sync.Mutex
	items   []T
	cursor  int
	ordered bool
}

// NewSliceSplit creates a new in-memory Split[T] over items.
func NewSliceSplit[T any](items []T, ordered bool) Split[T] {
	return &sliceSplit[T]{
		items:   items,
		ordered: ordered,
	}
}

func (s *sliceSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("slice split peek: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cursor >= len(s.items) {
		return 0, io.EOF
	}

	n := copy(dst, s.items[s.cursor:])
	return n, nil
}

func (s *sliceSplit[T]) Discard(ctx context.Context, n int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("slice split discard: %w", err)
	}
	if n <= 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rem := len(s.items) - s.cursor
	if rem <= 0 {
		return 0, io.EOF
	}

	discarded := min(n, rem)
	s.cursor += discarded
	if discarded < n {
		return discarded, io.EOF
	}
	return discarded, nil
}

func (s *sliceSplit[T]) Read(ctx context.Context, dst []T) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("slice split read: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cursor >= len(s.items) {
		return 0, io.EOF
	}

	n := copy(dst, s.items[s.cursor:])
	s.cursor += n
	return n, nil
}

func (s *sliceSplit[T]) Len() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.items) - s.cursor, true
}

func (s *sliceSplit[T]) IsOrdered() bool {
	return s.ordered
}

func (s *sliceSplit[T]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = nil
	s.cursor = 0
	return nil
}

func (s *sliceSplit[T]) ByteSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	remaining := len(s.items) - s.cursor
	if remaining <= 0 {
		return 1
	}
	var zero T
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	return remaining * sz
}
