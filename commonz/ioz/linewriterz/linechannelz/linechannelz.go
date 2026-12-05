package linechannelz

import (
	"fmt"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz"
)

// EventType defines the type of event emitted by LineChannel.
type EventType int

const (
	// EventWriterOpen is emitted when a new LineWriter is registered via NewWriter.
	EventWriterOpen EventType = iota
	// EventLine is emitted when a LineWriter produces a complete or chunked line.
	EventLine
	// EventWriterClose is emitted when a LineWriter is closed.
	EventWriterClose
)

func (e EventType) String() string {
	switch e {
	case EventWriterOpen:
		return "WriterOpen"
	case EventLine:
		return "Line"
	case EventWriterClose:
		return "WriterClose"
	default:
		return fmt.Sprintf("EventType(%d)", e)
	}
}

// Event represents an event emitted to the LineChannel.
type Event[T any] struct {
	Type   EventType
	State  T
	Line   *linez.Line
	Writer *linewriterz.LineWriter
}

// LineChannel multiplexes events from multiple LineWriters into a single channel.
// It is safe for concurrent use by multiple goroutines.
type LineChannel[T any] struct {
	events chan Event[T]
	done   chan struct{}
	closed bool
	mu     sync.Mutex
	wg     sync.WaitGroup
}

// New creates a new LineChannel with the specified buffer capacity.
// If capacity is negative, an unbuffered channel is created.
func New[T any](capacity int) *LineChannel[T] {
	if capacity < 0 {
		capacity = 0
	}
	return &LineChannel[T]{
		events: make(chan Event[T], capacity),
		done:   make(chan struct{}),
	}
}

// Channel returns the receive-only channel of events.
func (lc *LineChannel[T]) Channel() <-chan Event[T] {
	return lc.events
}

// IsClosed returns true if the LineChannel has been closed.
func (lc *LineChannel[T]) IsClosed() bool {
	lc.mu.Lock()
	defer lc.mu.Unlock()
	return lc.closed
}

func (lc *LineChannel[T]) send(event Event[T]) error {
	lc.mu.Lock()
	if lc.closed {
		lc.mu.Unlock()
		return fmt.Errorf("line channel is closed")
	}
	lc.wg.Add(1)
	lc.mu.Unlock()
	defer lc.wg.Done()

	select {
	case <-lc.done:
		return fmt.Errorf("line channel is closed")
	case lc.events <- event:
		return nil
	}
}

// NewWriter creates and registers a new LineWriter for the given state.
// Emits an EventWriterOpen event to the channel.
// If max is provided, the first value specifies the maximum line length for the writer.
// Returns an error if the LineChannel is closed.
func (lc *LineChannel[T]) NewWriter(state T, max ...int) (*linewriterz.LineWriter, error) {
	maxVal := 0
	if len(max) > 0 {
		maxVal = max[0]
	}

	writer := &linewriterz.LineWriter{
		Max: maxVal,
	}

	err := lc.send(Event[T]{
		Type:   EventWriterOpen,
		State:  state,
		Writer: writer,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to register new writer: %w", err)
	}

	writer.OnLine = func(line *linez.Line) error {
		err := lc.send(Event[T]{
			Type:   EventLine,
			State:  state,
			Line:   line,
			Writer: writer,
		})
		if err != nil {
			return fmt.Errorf("failed to send line event: %w", err)
		}
		return nil
	}

	writer.OnClose = func() error {
		err := lc.send(Event[T]{
			Type:   EventWriterClose,
			State:  state,
			Writer: writer,
		})
		if err != nil {
			return fmt.Errorf("failed to send close event: %w", err)
		}
		return nil
	}

	return writer, nil
}

// Close closes the LineChannel, unblocks any pending sends, and closes the event channel.
// Subsequent calls to Close are no-ops and return nil.
func (lc *LineChannel[T]) Close() error {
	lc.mu.Lock()
	if lc.closed {
		lc.mu.Unlock()
		return nil
	}
	lc.closed = true
	close(lc.done)
	lc.mu.Unlock()

	lc.wg.Wait()
	close(lc.events)
	return nil
}
