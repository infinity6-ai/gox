package dynchan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/core/element"
)

// ErrClosed is returned by operations on a closed DynChan when no data remains.
var ErrClosed = errors.New("dynchan: buffer closed")

// Options configures byte budget bounds for a DynChan buffer.
type Options struct {
	MinBytes int64
	MaxBytes int64
}

// DynChan is an auto-resizable ring buffer bounded strictly by byte budget rather than item count.
// It provides backpressure, active GC pointer hygiene, oversized element handling, and leak-free cancellation.
type DynChan[T any] struct {
	mu       sync.Mutex
	notEmpty *sync.Cond
	notFull  *sync.Cond

	items     []T
	itemSizes []int64
	head      int
	count     int

	currentBytes int64
	minBytes     int64
	maxBytes     int64
	closed       bool
}

// New creates a new DynChan with the specified options.
func New[T any](opts Options) *DynChan[T] {
	minBytes := opts.MinBytes
	if minBytes < 0 {
		minBytes = 0
	}
	maxBytes := opts.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 10 * 1024 * 1024 // 10 MB default
	}
	if minBytes > maxBytes {
		minBytes = maxBytes
	}

	d := &DynChan[T]{
		minBytes: minBytes,
		maxBytes: maxBytes,
	}
	d.notEmpty = sync.NewCond(&d.mu)
	d.notFull = sync.NewCond(&d.mu)
	return d
}

func (d *DynChan[T]) isFullFor(itemBytes int64) bool {
	// Oversized item rule: always admit into empty buffer to prevent deadlocks.
	if d.count == 0 {
		return false
	}
	return d.currentBytes+itemBytes > d.maxBytes
}

// Push writes an item into the buffer.
// Blocks cooperatively if the buffer's byte budget is exceeded.
func (d *DynChan[T]) Push(ctx context.Context, item T) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("dynchan push context: %w", err)
	}

	itemBytes := int64(element.SizeOf(item))
	if itemBytes <= 0 {
		itemBytes = 1
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return ErrClosed
	}

	if d.isFullFor(itemBytes) {
		stop := context.AfterFunc(ctx, func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.notFull.Broadcast()
		})
		defer stop()

		for d.isFullFor(itemBytes) && !d.closed && ctx.Err() == nil {
			d.notFull.Wait()
		}

		if err := ctx.Err(); err != nil {
			return fmt.Errorf("dynchan push wait context: %w", err)
		}
		if d.closed {
			return ErrClosed
		}
	}

	// Insert item into circular buffer
	if d.count == len(d.items) {
		d.grow()
	}

	insertIdx := (d.head + d.count) % len(d.items)
	d.items[insertIdx] = item
	d.itemSizes[insertIdx] = itemBytes
	d.count++
	d.currentBytes += itemBytes

	d.notEmpty.Signal()
	return nil
}

// Pop retrieves an item from the buffer.
// Blocks if the buffer is empty until an item is pushed, buffer is closed, or ctx is cancelled.
// When closed and drained completely, returns io.EOF.
func (d *DynChan[T]) Pop(ctx context.Context) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, fmt.Errorf("dynchan pop context: %w", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.count == 0 && !d.closed {
		stop := context.AfterFunc(ctx, func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.notEmpty.Broadcast()
		})
		defer stop()

		for d.count == 0 && !d.closed && ctx.Err() == nil {
			d.notEmpty.Wait()
		}
	}

	if d.count == 0 {
		if err := ctx.Err(); err != nil {
			return zero, fmt.Errorf("dynchan pop wait context: %w", err)
		}
		if d.closed {
			return zero, io.EOF
		}
	}

	item := d.items[d.head]
	itemBytes := d.itemSizes[d.head]

	// Active GC pointer hygiene: zero out slice slot immediately
	d.items[d.head] = zero
	d.itemSizes[d.head] = 0

	d.head = (d.head + 1) % len(d.items)
	d.count--
	d.currentBytes -= itemBytes
	if d.currentBytes < 0 {
		d.currentBytes = 0
	}

	// Slice reset when drained
	if d.count == 0 {
		d.head = 0
		d.currentBytes = 0
		if len(d.items) > 1024 {
			d.items = nil
			d.itemSizes = nil
		}
	}

	d.notFull.Signal()
	return item, nil
}

// PopBatch dequeues up to len(dst) items in a single synchronized operation.
// Blocks until at least one item is ready, closed, or cancelled.
func (d *DynChan[T]) PopBatch(ctx context.Context, dst []T) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("dynchan pop batch context: %w", err)
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	if d.count == 0 && !d.closed {
		stop := context.AfterFunc(ctx, func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			d.notEmpty.Broadcast()
		})
		defer stop()

		for d.count == 0 && !d.closed && ctx.Err() == nil {
			d.notEmpty.Wait()
		}
	}

	if d.count == 0 {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("dynchan pop batch wait context: %w", err)
		}
		if d.closed {
			return 0, io.EOF
		}
	}

	var zero T
	n := 0
	for n < len(dst) && d.count > 0 {
		dst[n] = d.items[d.head]
		d.currentBytes -= d.itemSizes[d.head]

		// GC pointer hygiene
		d.items[d.head] = zero
		d.itemSizes[d.head] = 0

		d.head = (d.head + 1) % len(d.items)
		d.count--
		n++
	}

	if d.currentBytes < 0 {
		d.currentBytes = 0
	}

	if d.count == 0 {
		d.head = 0
		d.currentBytes = 0
		if len(d.items) > 1024 {
			d.items = nil
			d.itemSizes = nil
		}
	}

	d.notFull.Broadcast()
	return n, nil
}

func (d *DynChan[T]) grow() {
	newCap := len(d.items) * 2
	if newCap == 0 {
		newCap = 16
	}

	newItems := make([]T, newCap)
	newSizes := make([]int64, newCap)
	for i := 0; i < d.count; i++ {
		srcIdx := (d.head + i) % len(d.items)
		newItems[i] = d.items[srcIdx]
		newSizes[i] = d.itemSizes[srcIdx]
	}

	d.items = newItems
	d.itemSizes = newSizes
	d.head = 0
}

// Close enters half-closed drain mode. Subsequent Push calls return ErrClosed.
// Pending and subsequent Pop calls continue returning buffered items until exhausted, then return io.EOF.
func (d *DynChan[T]) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return nil
	}
	d.closed = true
	d.notEmpty.Broadcast()
	d.notFull.Broadcast()
	return nil
}

// IsClosed returns whether Close has been called.
func (d *DynChan[T]) IsClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// Len returns the number of buffered items.
func (d *DynChan[T]) Len() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.count
}

// ByteSize returns the current memory footprint of buffered items.
func (d *DynChan[T]) ByteSize() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.currentBytes
}

// Limit returns the current maximum byte budget.
func (d *DynChan[T]) Limit() int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.maxBytes
}

// SetLimit adjusts the byte budget dynamically and notifies waiting producers.
func (d *DynChan[T]) SetLimit(maxBytes int64) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if maxBytes < d.minBytes {
		maxBytes = d.minBytes
	}
	d.maxBytes = maxBytes
	d.notFull.Broadcast()
}

// IsFull reports whether current buffered bytes exceed or meet maxBytes.
func (d *DynChan[T]) IsFull() bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.count == 0 {
		return false
	}
	return d.currentBytes >= d.maxBytes
}
