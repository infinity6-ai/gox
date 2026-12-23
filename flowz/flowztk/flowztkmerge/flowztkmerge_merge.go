package flowztkmerge

import (
	"context"
	"fmt"
	"io"
	"sync"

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

	// Pass 1: Prioritize branches that have ReadyNewSplits() > 0 without blocking
	for i := 0; i < len(m.inputs) && totalRead < len(dst); i++ {
		idx := (m.nextIdx + i) % len(m.inputs)
		if m.isEOF[idx] {
			continue
		}

		in := m.inputs[idx]
		if ra, ok := in.(flowz.ReadinessAware); ok && ra.ReadyNewSplits() > 0 {
			want := min(len(dst)-totalRead, ra.ReadyNewSplits())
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

func (m *MergePipe[T]) SplitCount() (int, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		count, ok := in.SplitCount()
		if !ok {
			return 0, false
		}
		total += count
	}
	return total, true
}

func (m *MergePipe[T]) IsSplitsOrdered() bool {
	return false // Merged streams interleave
}

func (m *MergePipe[T]) Name() string {
	return "merged"
}

func (m *MergePipe[T]) IsElementsOrdered() bool {
	return true
}

func (m *MergePipe[T]) Metrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

func (m *MergePipe[T]) ReadyNewSplits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		if ra, ok := in.(flowz.ReadinessAware); ok {
			total += ra.ReadyNewSplits()
		}
	}
	return total
}

func (m *MergePipe[T]) ReadyToRead() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	total := 0
	for i, in := range m.inputs {
		if m.isEOF[i] {
			continue
		}
		if ra, ok := in.(flowz.ReadinessAware); ok {
			total += ra.ReadyToRead()
		}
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
		if ra, ok := in.(flowz.ReadinessAware); ok && ra.IsFull() {
			return true
		}
	}
	return false
}

// EmptyPipe represents a permanently exhausted Pipe.
type EmptyPipe[T any] struct{}

func (EmptyPipe[T]) Name() string { return "empty" }
func (EmptyPipe[T]) ReadSplits(context.Context, []flowz.Split[T]) (int, error) {
	return 0, io.EOF
}
func (EmptyPipe[T]) SplitCount() (int, bool)              { return 0, true }
func (EmptyPipe[T]) IsSplitsOrdered() bool                { return true }
func (EmptyPipe[T]) IsElementsOrdered() bool              { return true }
func (EmptyPipe[T]) Metrics() metric.TelemetrySnapshot    { return metric.TelemetrySnapshot{} }
func (EmptyPipe[T]) ReadyNewSplits() int                  { return 0 }
func (EmptyPipe[T]) ReadyToRead() int                     { return 0 }
func (EmptyPipe[T]) IsFull() bool                         { return false }
