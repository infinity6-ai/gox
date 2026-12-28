package flowztkbroadcast

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Broadcast fans out an input Pipe into two identical, independent downstream pipes.
// Each branch receives a copy of all splits produced by the upstream flowz.
func Broadcast[T any](in flowz.Pipe[T]) (flowz.Pipe[T], flowz.Pipe[T]) {
	b := &BroadcastBroadcaster[T]{
		in: in,
	}
	p1 := &BroadcastBranch[T]{broadcaster: b, branchID: 0}
	p2 := &BroadcastBranch[T]{broadcaster: b, branchID: 1}
	return p1, p2
}

// BroadcastBroadcaster manages split duplication across multiple downstream branches.
type BroadcastBroadcaster[T any] struct {
	mu          sync.Mutex
	in          flowz.Pipe[T]
	queues      [2][]flowz.Split[T]
	upstreamEOF bool
	metrics     metric.AtomicMetrics
}

func (b *BroadcastBroadcaster[T]) readSplits(ctx context.Context, branchID int, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	// If this branch's queue is empty and upstream is not EOF, pull from upstream and duplicate
	if len(b.queues[branchID]) == 0 && !b.upstreamEOF {
		pullTarget := max(len(dst), 4)
		inSplits := make([]flowz.Split[T], pullTarget)
		n, err := b.in.ReadSplits(ctx, inSplits)
		if n > 0 {
			for i := 0; i < n; i++ {
				sp := inSplits[i]
				items, readErr := func() ([]T, error) {
					defer sp.Close()
					var items []T
					buf := make([]T, 256)
					for {
						numRead, rErr := sp.Read(ctx, buf, len(buf))
						if numRead > 0 {
							items = append(items, buf[:numRead]...)
						}
						if rErr == io.EOF {
							break
						}
						if rErr != nil {
							return nil, fmt.Errorf("broadcast read upstream split: %w", rErr)
						}
					}
					return items, nil
				}()
				if readErr != nil {
					return 0, readErr
				}

				// Duplicate for both branches
				itemsCopy := make([]T, len(items))
				copy(itemsCopy, items)

				b.queues[0] = append(b.queues[0], flowz.NewSliceSplit(items, true))
				b.queues[1] = append(b.queues[1], flowz.NewSliceSplit(itemsCopy, true))
				b.metrics.ElementsIn.Add(int64(len(items)))
			}
		}

		if err == io.EOF {
			b.upstreamEOF = true
		} else if err != nil {
			return 0, fmt.Errorf("broadcast pull upstream: %w", err)
		}
	}

	// Pop splits from this branch's queue
	q := b.queues[branchID]
	if len(q) == 0 {
		if b.upstreamEOF {
			return 0, io.EOF
		}
		return 0, nil
	}

	n := min(len(dst), len(q))
	copy(dst, q[:n])
	b.queues[branchID] = q[n:]
	b.metrics.ElementsOut.Add(int64(n))

	return n, nil
}

func (b *BroadcastBroadcaster[T]) isReadyNewSplits(branchID int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	queued := len(b.queues[branchID])
	if queued > 0 {
		return queued
	}
	if b.upstreamEOF {
		return 0
	}
	return b.in.IsReadyNewSplits()
}

func (b *BroadcastBroadcaster[T]) isReadyToRead(branchID int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	queued := len(b.queues[branchID])
	if queued > 0 {
		return queued
	}
	if b.upstreamEOF {
		return 0
	}
	return b.in.IsReadyToRead()
}

func (b *BroadcastBroadcaster[T]) isFull() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.queues[0]) > 1000 || len(b.queues[1]) > 1000
}

// BroadcastBranch represents one downstream consumer of a Broadcast stage.
type BroadcastBranch[T any] struct {
	broadcaster *BroadcastBroadcaster[T]
	branchID    int
}

func (b *BroadcastBranch[T]) GetName() string {
	return fmt.Sprintf("%s.branch%d", b.broadcaster.in.GetName(), b.branchID)
}

func (b *BroadcastBranch[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	return b.broadcaster.readSplits(ctx, b.branchID, dst)
}

func (b *BroadcastBranch[T]) GetSplitTotal() optionalz.Optional[int] {
	return b.broadcaster.in.GetSplitTotal()
}

func (b *BroadcastBranch[T]) IsSplitsOrdered() bool {
	return b.broadcaster.in.IsSplitsOrdered()
}

func (b *BroadcastBranch[T]) IsSplitsStatic() bool {
	return b.broadcaster.in.IsSplitsStatic()
}

func (b *BroadcastBranch[T]) IsElementsOrdered() bool {
	return b.broadcaster.in.IsElementsOrdered()
}

func (b *BroadcastBranch[T]) GetMetrics() metric.TelemetrySnapshot {
	return b.broadcaster.metrics.Snapshot()
}

func (b *BroadcastBranch[T]) IsReadyNewSplits() int {
	return b.broadcaster.isReadyNewSplits(b.branchID)
}

func (b *BroadcastBranch[T]) IsReadyToRead() int {
	return b.broadcaster.isReadyToRead(b.branchID)
}

func (b *BroadcastBranch[T]) IsFull() bool {
	return b.broadcaster.isFull()
}
