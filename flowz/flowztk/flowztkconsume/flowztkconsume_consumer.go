package flowztkconsume

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Consumer is an active terminal task that drains splits from an upstream Pipe,
// accumulates per-split state S, and incrementally reduces splits into a final result R.
// It implements task.Task for execution within the central capacity scheduler.
type Consumer[T any, S any, R any] struct {
	task.Base
	mu          sync.Mutex
	inPipe      flowz.Pipe[T]
	opts        Options[T, S, R]
	control     Control
	initialized bool
	result      R
	seq         int
	nextSeq     int
	pending     map[int]S
}

// New creates a new Consumer task attached to the provided input Pipe.
func New[T any, S any, R any](in flowz.Pipe[T], opts Options[T, S, R]) *Consumer[T, S, R] {
	ctrl := opts.DefaultControl
	if ctrl.MaxPendingSplits <= 0 {
		if !ctrl.MaxConcurrency.IsNull() {
			ctrl.MaxPendingSplits = int(ctrl.MaxConcurrency) * 2
		} else {
			ctrl.MaxPendingSplits = 64
		}
	}
	c := &Consumer[T, S, R]{
		inPipe:  in,
		opts:    opts,
		control: ctrl,
		pending: make(map[int]S),
	}
	if in != nil {
		c.SetName(fmt.Sprintf("consume(%s)", in.Name()))
	} else {
		c.SetName("consume")
	}
	return c
}

// Consume is a one-line execution helper that registers a Consumer on in,
// executes the scheduler, and returns the accumulated result.
func Consume[T any, S any, R any](
	ctx context.Context,
	in flowz.Pipe[T],
	opts Options[T, S, R],
	schedOpts scheduler.Options,
) (R, error) {
	c := New(in, opts)
	sched := scheduler.New(schedOpts)
	sched.Register(c)
	if err := sched.Run(ctx); err != nil {
		var zero R
		return zero, fmt.Errorf("consume run: %w", err)
	}
	return c.Result(), nil
}

// Result returns the accumulated final result.
func (c *Consumer[T, S, R]) Result() R {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.result
}

// Control returns a snapshot of the active stage control configuration.
func (c *Consumer[T, S, R]) Control() Control {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.control
}

// ShouldOrderSplits reports whether this consumer will enforce split sequence ordering during reduction.
func (c *Consumer[T, S, R]) ShouldOrderSplits() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shouldOrderSplits()
}

// ShouldOrderElements reports whether element ordering within splits is enforced.
func (c *Consumer[T, S, R]) ShouldOrderElements() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.control.IgnoreElementsOrdering {
		return false
	}
	if c.inPipe != nil && !c.inPipe.IsElementsOrdered() {
		return false
	}
	return true
}

func (c *Consumer[T, S, R]) shouldOrderSplits() bool {
	if c.control.IgnoreSplitsOrdering {
		return false
	}
	if c.inPipe != nil && !c.inPipe.IsSplitsOrdered() {
		return false
	}
	return true
}

// RunBegin initializes the master result object before any worker is dispatched.
func (c *Consumer[T, S, R]) RunBegin(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.initResult(ctx)
}

func (c *Consumer[T, S, R]) initResult(ctx context.Context) error {
	if c.initialized {
		return nil
	}
	if c.opts.BeginResult == nil {
		return fmt.Errorf("consumer begin result: BeginResult is required")
	}

	var pipeInfo flowz.PipeInfo
	if c.inPipe != nil {
		pipeInfo = c.inPipe
	}
	res, ctrl, err := c.opts.BeginResult(ctx, pipeInfo)
	if err != nil {
		return fmt.Errorf("consumer begin result: %w", err)
	}
	c.result = res

	if ctrl == (Control{}) && c.opts.DefaultControl != (Control{}) {
		ctrl = c.opts.DefaultControl
	}
	if ctrl.MaxPendingSplits <= 0 {
		if !ctrl.MaxConcurrency.IsNull() {
			ctrl.MaxPendingSplits = int(ctrl.MaxConcurrency) * 2
		} else {
			ctrl.MaxPendingSplits = 64
		}
	}
	c.control = ctrl
	c.initialized = true
	return nil
}

func (c *Consumer[T, S, R]) routineDemandParams() (shouldOrder bool, pendingCount int, maxPending int, maxConcurrency flowz.Concurrency) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shouldOrderSplits(), len(c.pending), c.control.MaxPendingSplits, c.control.MaxConcurrency
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness.
func (c *Consumer[T, S, R]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || c.Status() >= task.StatusFinalizing || c.inPipe == nil {
		return 0
	}

	shouldOrder, pendingCount, maxPending, maxConcurrency := c.routineDemandParams()

	if shouldOrder && pendingCount >= maxPending {
		return 0
	}

	active := c.ActiveRoutines()
	if readyAware, ok := c.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := c.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF worker
			}
			return 0
		}
		target := maxConcurrency.Get(1, ready)
		demand := target - active
		if demand < 0 {
			return 0
		}
		return demand
	}

	target := maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// claimNextSplit reads the next split from inPipe and allocates its sequence number under lock.
func (c *Consumer[T, S, R]) claimNextSplit(ctx context.Context) (flowz.Split[T], int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	var splitBuf [1]flowz.Split[T]
	n, err := c.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		return nil, 0, fmt.Errorf("consumer read splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}
	split := splitBuf[0]
	mySeq := c.seq
	c.seq++
	return split, mySeq, nil
}

// storeAndReduce handles split accumulation completion. If split ordering is relaxed, it reduces
// immediately. If ordering is enforced, it resequences splits by sequence ID and reduces contiguous runs.
func (c *Consumer[T, S, R]) storeAndReduce(ctx context.Context, mySeq int, acc S) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	pipeParams := PipeParams{
		Control: c.control,
	}
	if c.inPipe != nil {
		pipeParams.Pipe = c.inPipe
	}

	if !c.shouldOrderSplits() {
		if c.opts.Reduce == nil {
			return fmt.Errorf("consumer reduce: Reduce is required")
		}
		if err := c.opts.Reduce(ctx, pipeParams, c.result, []S{acc}); err != nil {
			return fmt.Errorf("consumer reduce: %w", err)
		}
		return nil
	}

	c.pending[mySeq] = acc

	var batch []S
	for {
		item, found := c.pending[c.nextSeq]
		if !found {
			break
		}
		delete(c.pending, c.nextSeq)
		batch = append(batch, item)
		c.nextSeq++
	}

	if len(batch) > 0 {
		if c.opts.Reduce == nil {
			return fmt.Errorf("consumer reduce: Reduce is required")
		}
		if err := c.opts.Reduce(ctx, pipeParams, c.result, batch); err != nil {
			return fmt.Errorf("consumer reduce: %w", err)
		}
	}
	return nil
}

func (c *Consumer[T, S, R]) ensureInitAndGetControl(ctx context.Context) (Control, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.initialized {
		if err := c.initResult(ctx); err != nil {
			return Control{}, err
		}
	}
	return c.control, nil
}

// RunOne executes one step of consuming a single Split from the upstream pipe.
func (c *Consumer[T, S, R]) RunOne(ctx context.Context) error {
	if c.Status() >= task.StatusFinalizing || c.inPipe == nil {
		return io.EOF
	}

	ctrl, err := c.ensureInitAndGetControl(ctx)
	if err != nil {
		return err
	}

	split, mySeq, err := c.claimNextSplit(ctx)
	if err != nil || split == nil {
		return err // nil is returned when n == 0; io.EOF is returned at end of pipe
	}
	defer split.Close()

	if c.opts.BeginSplit == nil {
		return fmt.Errorf("consumer begin split: BeginSplit is required")
	}
	if c.opts.Consume == nil {
		return fmt.Errorf("consumer consume: Consume is required")
	}

	splitParams := SplitParams{
		Pipe: PipeParams{
			Control: ctrl,
		},
		Split: split,
	}
	if c.inPipe != nil {
		splitParams.Pipe.Pipe = c.inPipe
	}

	acc, err := c.opts.BeginSplit(ctx, splitParams)
	if err != nil {
		return fmt.Errorf("consumer begin split: %w", err)
	}
	if c.opts.DeferSplit != nil {
		defer c.opts.DeferSplit(ctx, splitParams, acc)
	}

	consumeFn := func(elements []T) (int, error) {
		return split.Read(ctx, elements)
	}

	if err := c.opts.Consume(ctx, splitParams, acc, consumeFn); err != nil {
		return fmt.Errorf("consumer consume: %w", err)
	}

	if c.opts.EndSplit != nil {
		if err := c.opts.EndSplit(ctx, splitParams, acc); err != nil {
			return fmt.Errorf("consumer end split: %w", err)
		}
	}

	if err := c.storeAndReduce(ctx, mySeq, acc); err != nil {
		return err
	}

	return nil
}

// RunFinalize is called after all RunOne workers have completed, triggering EndResult and DeferResult.
func (c *Consumer[T, S, R]) RunFinalize(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	pipeParams := PipeParams{
		Control: c.control,
	}
	if c.inPipe != nil {
		pipeParams.Pipe = c.inPipe
	}

	if c.opts.DeferResult != nil {
		defer c.opts.DeferResult(ctx, pipeParams, c.result)
	}

	if c.shouldOrderSplits() && len(c.pending) > 0 {
		return fmt.Errorf("consumer finalize: %d unreduced pending splits remaining", len(c.pending))
	}

	if c.opts.EndResult != nil {
		if err := c.opts.EndResult(ctx, pipeParams, c.result); err != nil {
			return fmt.Errorf("consumer end result: %w", err)
		}
	}
	return nil
}