package flowztkbroadcast

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

const maxQueuedSplits = 1000

// Broadcast fans out an input Pipe into two identical, independent downstream pipes.
// Each branch receives a copy of all splits produced by the upstream flowz.
func Broadcast[T any](in flowz.Pipe[T]) (flowz.Pipe[T], flowz.Pipe[T]) {
	b := &BroadcastBroadcaster[T]{
		in: in,
	}
	b.cond = sync.NewCond(&b.mu)
	p1 := &BroadcastBranch[T]{broadcaster: b, branchID: 0}
	p2 := &BroadcastBranch[T]{broadcaster: b, branchID: 1}
	return p1, p2
}

// BroadcastBroadcaster manages split duplication across multiple downstream branches.
type BroadcastBroadcaster[T any] struct {
	mu            sync.Mutex
	cond          *sync.Cond
	in            flowz.Pipe[T]
	queues        [2][]flowz.Split[T]
	pulling       bool
	upstreamEOF   bool
	upstreamErr   error
	branchMetrics [2]metric.AtomicMetrics
}

func (b *BroadcastBroadcaster[T]) readSplits(ctx context.Context, branchID int, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	for {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("broadcast read splits: %w", err)
		}

		if n, eof, err := b.tryPopQueue(branchID, dst); n > 0 || eof || err != nil {
			return n, err
		}

		hasData, isPuller, eof, err := b.waitForTurnOrData(ctx, branchID)
		if err != nil {
			return 0, err
		}
		if eof {
			return 0, io.EOF
		}
		if hasData {
			continue
		}
		if !isPuller {
			continue
		}

		pullTarget := max(len(dst), 4)
		d0, d1, elemsIn, readErr, pullErr := b.pullUpstream(ctx, pullTarget)
		b.commitPull(d0, d1, elemsIn, readErr, pullErr)
	}
}

func (b *BroadcastBroadcaster[T]) tryPopQueue(branchID int, dst []flowz.Split[T]) (int, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.queues[branchID]) > 0 {
		n := min(len(dst), len(b.queues[branchID]))
		copy(dst, b.queues[branchID][:n])
		for i := 0; i < n; i++ {
			b.queues[branchID][i] = nil // GC hygiene
		}
		b.queues[branchID] = b.queues[branchID][n:]

		var elemsOut int64
		for i := 0; i < n; i++ {
			if total, ok := dst[i].ElementTotal().Get(); ok && total >= 0 {
				elemsOut += int64(total)
			}
		}
		b.branchMetrics[branchID].ElementsOut.Add(elemsOut)
		b.cond.Broadcast()
		return n, false, nil
	}

	if b.upstreamErr != nil {
		return 0, false, b.upstreamErr
	}

	if b.upstreamEOF {
		return 0, true, io.EOF
	}

	return 0, false, nil
}

func (b *BroadcastBroadcaster[T]) waitForTurnOrData(ctx context.Context, branchID int) (hasData bool, isPuller bool, eof bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	otherBranch := 1 - branchID

	stop := context.AfterFunc(ctx, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.cond.Broadcast()
	})
	defer stop()

	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return false, false, false, fmt.Errorf("broadcast wait: %w", ctxErr)
		}

		if len(b.queues[branchID]) > 0 {
			return true, false, false, nil
		}

		if b.upstreamErr != nil {
			return false, false, false, b.upstreamErr
		}

		if b.upstreamEOF {
			return false, false, true, io.EOF
		}

		// If the other branch's queue is full, wait for it to drain
		if len(b.queues[otherBranch]) >= maxQueuedSplits {
			b.cond.Wait()
			continue
		}

		// If another routine is already pulling, wait for it to finish
		if b.pulling {
			b.cond.Wait()
			continue
		}

		// Claim puller role
		b.pulling = true
		return false, true, false, nil
	}
}

func (b *BroadcastBroadcaster[T]) pullUpstream(ctx context.Context, pullTarget int) (duped0, duped1 []flowz.Split[T], elemsIn int64, readErr, pullErr error) {
	inSplits := make([]flowz.Split[T], pullTarget)
	n, err := b.in.ReadSplits(ctx, inSplits)
	pullErr = err

	if n > 0 {
		for i := 0; i < n; i++ {
			sp := inSplits[i]
			if readErr != nil {
				_ = sp.Close()
				continue
			}

			items, dErr := drainSplit(ctx, sp)
			if dErr != nil {
				readErr = dErr
				continue
			}

			ordered := sp.IsOrdered()
			duped0 = append(duped0, flowz.NewSliceSplit(items, ordered))
			duped1 = append(duped1, flowz.NewSliceSplit(items, ordered))
			elemsIn += int64(len(items))
		}
	}
	return
}

func (b *BroadcastBroadcaster[T]) commitPull(duped0, duped1 []flowz.Split[T], elemsIn int64, readErr, pullErr error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.pulling = false

	if elemsIn > 0 {
		b.branchMetrics[0].ElementsIn.Add(elemsIn)
		b.branchMetrics[1].ElementsIn.Add(elemsIn)
	}

	if len(duped0) > 0 {
		b.queues[0] = append(b.queues[0], duped0...)
		b.queues[1] = append(b.queues[1], duped1...)
	}

	if readErr != nil {
		b.upstreamErr = readErr
	} else if pullErr == io.EOF {
		b.upstreamEOF = true
	} else if pullErr != nil {
		b.upstreamErr = fmt.Errorf("broadcast pull upstream: %w", pullErr)
	}

	b.cond.Broadcast()
}

func drainSplit[T any](ctx context.Context, sp flowz.Split[T]) ([]T, error) {
	defer func() {
		_ = sp.Close()
	}()

	var items []T
	if total, ok := sp.ElementTotal().Get(); ok && total > 0 {
		items = make([]T, 0, total)
	}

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
}

func (b *BroadcastBroadcaster[T]) isReadyNewSplits(branchID int) int {
	b.mu.Lock()
	defer b.mu.Unlock()

	queued := len(b.queues[branchID])
	if queued > 0 {
		return queued
	}
	if b.upstreamEOF || b.upstreamErr != nil {
		return 0
	}
	otherBranch := 1 - branchID
	if len(b.queues[otherBranch]) >= maxQueuedSplits {
		return 0
	}
	return b.in.IsReadyNewSplits()
}

func (b *BroadcastBroadcaster[T]) isReadyToRead(branchID int) int {
	b.mu.Lock()
	defer b.mu.Unlock()

	queued := len(b.queues[branchID])
	if queued > 0 {
		totalElems := 0
		for _, sp := range b.queues[branchID] {
			if count, ok := sp.ElementTotal().Get(); ok {
				totalElems += count
			} else {
				totalElems++
			}
		}
		return totalElems
	}
	if b.upstreamEOF || b.upstreamErr != nil {
		return 0
	}
	otherBranch := 1 - branchID
	if len(b.queues[otherBranch]) >= maxQueuedSplits {
		return 0
	}
	return b.in.IsReadyToRead()
}

func (b *BroadcastBroadcaster[T]) isFull(branchID int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return len(b.queues[branchID]) >= maxQueuedSplits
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
	return b.broadcaster.branchMetrics[b.branchID].Snapshot()
}

func (b *BroadcastBranch[T]) IsReadyNewSplits() int {
	return b.broadcaster.isReadyNewSplits(b.branchID)
}

func (b *BroadcastBranch[T]) IsReadyToRead() int {
	return b.broadcaster.isReadyToRead(b.branchID)
}

func (b *BroadcastBranch[T]) IsFull() bool {
	return b.broadcaster.isFull(b.branchID)
}
