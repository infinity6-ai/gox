package flowztkmerge

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Merge combines multiple input pipes into a single Pipe, pulling from whichever has ready data
// with round-robin arbitration to prevent branch starvation and deadlocks.
func Merge[T any](inputs ...flowz.Pipe[T]) flowz.Pipe[T] {
	if len(inputs) == 0 {
		return &EmptyPipe[T]{}
	}
	if len(inputs) == 1 {
		return inputs[0]
	}
	return &MergePipe[T]{
		inputs: inputs,
		active: len(inputs),
		isEOF:  make([]bool, len(inputs)),
	}
}

// MergePipe combines multiple inputs using round-robin non-blocking priority.
type MergePipe[T any] struct {
	mu      sync.Mutex
	inputs  []flowz.Pipe[T]
	active  int
	isEOF   []bool
	nextIdx int
	metrics metric.AtomicMetrics
}

func (m *MergePipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("merge pipe context: %w", err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == 0 {
		return 0, io.EOF
	}

	totalRead := 0

	// Pass 1: Prioritize branches that have IsReadyNewSplits() > 0 without blocking
	for i := 0; i < len(m.inputs) && totalRead < len(dst); i++ {
		idx := (m.nextIdx + i) % len(m.inputs)
		if m.isEOF[idx] {
			continue
		}

		in := m.inputs[idx]
		if in.IsReadyNewSplits() > 0 {
			want := min(len(dst)-totalRead, in.IsReadyNewSplits())
			n, err := in.ReadSplits(ctx, dst[totalRead:totalRead+want])
			if n > 0 {
				totalRead += n
				m.nextIdx = (idx + 1) % len(m.inputs)
			}
			if err == io.EOF {
				m.isEOF[idx] = true
				m.active--
			} else if err != nil {
				return totalRead, fmt.Errorf("merge read ready branch %d: %w", idx, err)
			}
		}
	}

	// Pass 2: If no branch had immediately ready splits, pull sequentially from next active branch
	if totalRead == 0 && m.active > 0 {
		for i := 0; i < len(m.inputs); i++ {
			idx := (m.nextIdx + i) % len(m.inputs)
			if m.isEOF[idx] {
				continue
			}

			in := m.inputs[idx]
			n, err := in.ReadSplits(ctx, dst[totalRead:totalRead+1])
			if n > 0 {
				totalRead += n
				m.nextIdx = (idx + 1) % len(m.inputs)
			}
			if err == io.EOF {
				m.isEOF[idx] = true
				m.active--
				if totalRead > 0 {
					break
				}
				continue
			} else if err != nil {
				return totalRead, fmt.Errorf("merge read branch %d: %w", idx, err)
			}
			if totalRead > 0 {
				break
			}
		}
	}

	if totalRead > 0 {
		m.metrics.ElementsOut.Add(int64(totalRead))
		return totalRead, nil
	}

	if m.active == 0 {
		return 0, io.EOF
	}

	return 0, nil
}

func (m *MergePipe[T]) GetSplitTotal() optionalz.Optional[int] {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		count, ok := in.GetSplitTotal().Get()
		if !ok {
			return optionalz.Empty[int]()
		}
		total += count
	}
	return optionalz.Present(total)
}

func (m *MergePipe[T]) IsSplitsOrdered() bool {
	return false // Merged streams interleave
}

func (m *MergePipe[T]) IsSplitsStatic() bool {
	for _, in := range m.inputs {
		if !in.IsSplitsStatic() {
			return false
		}
	}
	return true
}

func (m *MergePipe[T]) GetName() string {
	return "merged"
}

func (m *MergePipe[T]) IsElementsOrdered() bool {
	for _, in := range m.inputs {
		if !in.IsElementsOrdered() {
			return false
		}
	}
	return true
}

func (m *MergePipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

func (m *MergePipe[T]) IsReadyNewSplits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		total += in.IsReadyNewSplits()
	}
	return total
}

func (m *MergePipe[T]) IsReadyToRead() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		total += in.IsReadyToRead()
	}
	return total
}

func (m *MergePipe[T]) IsFull() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		if in.IsFull() {
			return true
		}
	}
	return false
}

// EmptyPipe represents a permanently exhausted Pipe.
type EmptyPipe[T any] struct{}

func (EmptyPipe[T]) GetName() string { return "empty" }
func (EmptyPipe[T]) ReadSplits(context.Context, []flowz.Split[T]) (int, error) {
	return 0, io.EOF
}
func (EmptyPipe[T]) GetSplitTotal() optionalz.Optional[int] { return optionalz.Present(0) }
func (EmptyPipe[T]) IsSplitsOrdered() bool                  { return true }
func (EmptyPipe[T]) IsSplitsStatic() bool                   { return true }
func (EmptyPipe[T]) IsElementsOrdered() bool                { return true }
func (EmptyPipe[T]) GetMetrics() metric.TelemetrySnapshot   { return metric.TelemetrySnapshot{} }
func (EmptyPipe[T]) IsReadyNewSplits() int                  { return 0 }
func (EmptyPipe[T]) IsReadyToRead() int                     { return 0 }
func (EmptyPipe[T]) IsFull() bool                           { return false }
