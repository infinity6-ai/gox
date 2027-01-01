// Package flowztkcollect provides an active terminal task accumulating pipe elements into memory slices.
package flowztkcollect

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Collector accumulates elements from an input Pipe into an in-memory slice.
// It implements task.Task for execution within the central capacity scheduler.
type Collector[T any] struct {
	task.Base
	mu      sync.Mutex
	inPipe  flowz.Pipe[T]
	items   []T
	seq     int
	nextSeq int
	pending map[int][]T
}

// New creates a new Collector stage attached to the provided input Pipe.
func New[T any](in flowz.Pipe[T]) *Collector[T] {
	return &Collector[T]{
		inPipe:  in,
		pending: make(map[int][]T),
	}
}

// Collect is a one-line execution helper that registers a Collector on in,
// executes the scheduler, and returns the gathered items.
func Collect[T any](ctx context.Context, in flowz.Pipe[T], opts scheduler.Options) ([]T, error) {
	c := New(in)
	sched := scheduler.New(opts)
	sched.Register(c)
	if err := sched.Run(ctx); err != nil {
		return nil, fmt.Errorf("collect run: %w", err)
	}
	return c.Items(), nil
}

// Items returns a copy of the collected items.
func (c *Collector[T]) Items() []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	res := make([]T, len(c.items))
	copy(res, c.items)
	return res
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness.
func (c *Collector[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || c.Status() >= task.StatusFinalizing || c.inPipe == nil {
		return 0
	}

	active := c.ActiveRoutines()
	ready := c.inPipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := c.inPipe.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1 // Claim EOF worker
		}
		return 0
	}
	demand := min(ready, 4) - active
	if demand < 0 {
		return 0
	}
	return demand
}

// claimNextSplit reads the next split from inPipe and allocates its sequence number under lock.
func (c *Collector[T]) claimNextSplit(ctx context.Context) (flowz.Split[T], int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var splitBuf [1]flowz.Split[T]
	n, err := c.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		return nil, 0, fmt.Errorf("collector read splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}

	split := splitBuf[0]
	mySeq := c.seq
	c.seq++
	return split, mySeq, err
}

// storeItems places the collected split items into pending and drains contiguous batches under lock.
func (c *Collector[T]) storeItems(mySeq int, splitItems []T) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.pending[mySeq] = splitItems

	for {
		batch, found := c.pending[c.nextSeq]
		if !found {
			break
		}
		delete(c.pending, c.nextSeq)
		c.items = append(c.items, batch...)
		c.nextSeq++
	}
}

// RunOne executes one step of collecting items from one Split in the upstream flowz.
func (c *Collector[T]) RunOne(ctx context.Context) error {
	if c.Status() >= task.StatusFinalizing || c.inPipe == nil {
		return io.EOF
	}

	split, mySeq, err := c.claimNextSplit(ctx)
	if err != nil || split == nil {
		return err
	}
	defer split.Close()

	var splitItems []T
	buf := make([]T, 256)
	for {
		readCount, rErr := split.Read(ctx, buf, len(buf))
		if readCount > 0 {
			splitItems = append(splitItems, buf[:readCount]...)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("collector read split elements: %w", rErr)
		}
	}

	c.storeItems(mySeq, splitItems)

	return err
}

// StageSnapshot produces point-in-time telemetry for the scheduler observer and console monitor.
func (c *Collector[T]) StageSnapshot() metric.StageSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()

	var snap metric.TelemetrySnapshot
	if c.inPipe != nil {
		snap = c.inPipe.GetMetrics()
		snap.Pipes = []metric.PipeSnapshot{
			flowz.InPipeSnapshot(c.inPipe),
		}
	}
	count := int64(len(c.items))
	snap.ElementsIn = count
	snap.ElementsOut = count

	stageName := "collector"
	if c.inPipe != nil {
		stageName = c.inPipe.GetName()
	}
	return metric.NewStageSnapshot(stageName, snap)
}
