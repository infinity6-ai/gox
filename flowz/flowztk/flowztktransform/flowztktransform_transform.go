package flowztktransform

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Transform is an active stage task that claims splits from an upstream Pipe,
// processes them concurrently across parallel worker routines, and emits output splits
// into an asynchronous, backpressured Pipe.
// It implements task.Task for execution within the central capacity scheduler.
type Transform[In any, Out any, S any] struct {
	task.Base
	mu          sync.Mutex
	inPipe      flowz.Pipe[In]
	opts        Options[In, Out, S]
	writer      flowz.PipeWriter[Out]
	outPipe     flowz.Pipe[Out]
	control     Control
	state       S
	initialized bool
	seq         int
	nextSeq     int
	pending     map[int][]flowz.Split[Out]
}

type transformPipe[In any, Out any, S any] struct {
	flowz.Pipe[Out]
	transform *Transform[In, Out, S]
}

func (p *transformPipe[In, Out, S]) IsSplitsOrdered() bool {
	return p.transform.ShouldOrderSplits()
}

func (p *transformPipe[In, Out, S]) IsElementsOrdered() bool {
	return p.transform.ShouldOrderElements()
}

func (p *transformPipe[In, Out, S]) ReadyNewSplits() int {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.ReadyNewSplits()
	}
	return 1
}

func (p *transformPipe[In, Out, S]) ReadyToRead() int {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.ReadyToRead()
	}
	return 1
}

func (p *transformPipe[In, Out, S]) IsFull() bool {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.IsFull()
	}
	return false
}

// New creates a new Transform task attached to inPipe and returns the task and its read-only output Pipe.
func New[In any, Out any, S any](in flowz.Pipe[In], opts Options[In, Out, S]) (*Transform[In, Out, S], flowz.Pipe[Out]) {
	minBytes := opts.DefaultControl.BufferMinBytes
	if minBytes <= 0 {
		minBytes = 64 * 1024
	}
	maxBytes := opts.DefaultControl.BufferMaxBytes
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}

	pw := flowz.NewPipe[Out](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	ctrl := opts.DefaultControl
	if ctrl.MaxPendingSplits <= 0 {
		if !ctrl.MaxConcurrency.IsNull() {
			ctrl.MaxPendingSplits = int(ctrl.MaxConcurrency) * 2
		} else {
			ctrl.MaxPendingSplits = 64
		}
	}

	t := &Transform[In, Out, S]{
		inPipe:  in,
		opts:    opts,
		writer:  pw,
		control: ctrl,
		pending: make(map[int][]flowz.Split[Out]),
	}
	if in != nil {
		t.SetName(fmt.Sprintf("transform(%s)", in.Name()))
	} else {
		t.SetName("transform")
	}

	wrapper := &transformPipe[In, Out, S]{
		Pipe:      pw.Pipe(),
		transform: t,
	}
	t.outPipe = wrapper

	return t, wrapper
}

// Collect is a one-line execution helper that registers a Transform on in and a Collector on out,
// executes the scheduler, and returns all transformed elements.
func Collect[In any, Out any, S any](
	ctx context.Context,
	in flowz.Pipe[In],
	opts Options[In, Out, S],
	schedOpts scheduler.Options,
) ([]Out, error) {
	trans, outPipe := New(in, opts)
	collector := flowztkcollect.New(outPipe)
	sched := scheduler.New(schedOpts)
	sched.Register(trans)
	sched.Register(collector)
	if err := sched.Run(ctx); err != nil {
		return nil, fmt.Errorf("transform collect run: %w", err)
	}
	return collector.Items(), nil
}

// Pipe returns the read-only output Pipe.
func (t *Transform[In, Out, S]) Pipe() flowz.Pipe[Out] {
	return t.outPipe
}

// InPipe returns the upstream read-only Pipe.
func (t *Transform[In, Out, S]) InPipe() flowz.Pipe[In] {
	return t.inPipe
}

// State returns the stage-wide state object.
func (t *Transform[In, Out, S]) State() S {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// Control returns a snapshot of the active stage control configuration.
func (t *Transform[In, Out, S]) Control() Control {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.control
}

// ShouldOrderSplits reports whether this transform enforces split sequence ordering downstream.
func (t *Transform[In, Out, S]) ShouldOrderSplits() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shouldOrderSplits()
}

func (t *Transform[In, Out, S]) shouldOrderSplits() bool {
	if t.control.IgnoreSplitsOrdering {
		return false
	}
	if t.control.SplitsOrdered {
		return true
	}
	if t.inPipe != nil && !t.inPipe.IsSplitsOrdered() {
		return false
	}
	return true
}

// ShouldOrderElements reports whether element ordering within splits is enforced.
func (t *Transform[In, Out, S]) ShouldOrderElements() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shouldOrderElements()
}

func (t *Transform[In, Out, S]) shouldOrderElements() bool {
	if t.control.IgnoreElementsOrdering {
		return false
	}
	if t.control.ElementsOrdered {
		return true
	}
	if t.inPipe != nil && !t.inPipe.IsElementsOrdered() {
		return false
	}
	return true
}

// RunBegin initializes the master stage state before any worker is dispatched.
func (t *Transform[In, Out, S]) RunBegin(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.initTransform(ctx)
}

func (t *Transform[In, Out, S]) initTransform(ctx context.Context) error {
	if t.initialized {
		return nil
	}

	state := t.state
	ctrl := t.control

	if t.opts.BeginTransform != nil {
		var inInfo flowz.PipeInfo
		if t.inPipe != nil {
			inInfo = t.inPipe
		}
		st, c, err := t.opts.BeginTransform(ctx, inInfo)
		if err != nil {
			return fmt.Errorf("transform begin: %w", err)
		}
		state = st
		if c != (Control{}) {
			ctrl = c
		} else if t.opts.DefaultControl != (Control{}) {
			ctrl = t.opts.DefaultControl
		}
	}

	if ctrl.MaxPendingSplits <= 0 {
		if !ctrl.MaxConcurrency.IsNull() {
			ctrl.MaxPendingSplits = int(ctrl.MaxConcurrency) * 2
		} else {
			ctrl.MaxPendingSplits = 64
		}
	}

	t.state = state
	t.control = ctrl
	if ctrl.TotalElements > 0 {
		t.writer.SetTotalElements(ctrl.TotalElements)
	}
	if ctrl.TotalWork > 0 {
		t.writer.SetTotalWork(ctrl.TotalWork)
	}
	t.initialized = true
	return nil
}

func (t *Transform[In, Out, S]) routineDemandParams() (shouldOrder bool, pendingCount int, maxPending int, maxConcurrency flowz.Concurrency) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.shouldOrderSplits(), len(t.pending), t.control.MaxPendingSplits, t.control.MaxConcurrency
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness and downstream buffer capacity.
func (t *Transform[In, Out, S]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.inPipe == nil || t.writer == nil || t.writer.IsFull() {
		return 0
	}

	shouldOrder, pendingCount, maxPending, maxConcurrency := t.routineDemandParams()
	if shouldOrder && pendingCount >= maxPending {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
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
func (t *Transform[In, Out, S]) claimNextSplit(ctx context.Context) (flowz.Split[In], int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var splitBuf [1]flowz.Split[In]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		return nil, 0, fmt.Errorf("transform read splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}
	split := splitBuf[0]
	mySeq := t.seq
	t.seq++
	return split, mySeq, nil
}

// storeAndSend handles split transformation completion. If split ordering is relaxed, it sends
// splits immediately. If ordering is enforced, it resequences splits by sequence ID and sends contiguous runs.
func (t *Transform[In, Out, S]) storeAndSend(ctx context.Context, mySeq int, splits []flowz.Split[Out]) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.shouldOrderSplits() {
		if len(splits) > 0 {
			if _, err := t.writer.SendSplits(ctx, splits); err != nil {
				return fmt.Errorf("transform send splits: %w", err)
			}
		}
		return nil
	}

	t.pending[mySeq] = splits

	for {
		batch, found := t.pending[t.nextSeq]
		if !found {
			break
		}
		delete(t.pending, t.nextSeq)
		t.nextSeq++

		if len(batch) > 0 {
			if _, err := t.writer.SendSplits(ctx, batch); err != nil {
				return fmt.Errorf("transform send splits: %w", err)
			}
		}
	}

	return nil
}

func (t *Transform[In, Out, S]) ensureInitAndGetStateAndControl(ctx context.Context) (S, Control, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.initialized {
		if err := t.initTransform(ctx); err != nil {
			var zero S
			return zero, Control{}, err
		}
	}
	return t.state, t.control, nil
}

// RunOne executes one step of consuming a single Split from upstream, transforming it,
// and emitting the resulting splits into the output pipe.
func (t *Transform[In, Out, S]) RunOne(ctx context.Context) error {
	if t.Status() >= task.StatusFinalizing || t.inPipe == nil || t.writer == nil {
		return io.EOF
	}

	state, ctrl, err := t.ensureInitAndGetStateAndControl(ctx)
	if err != nil {
		return err
	}

	split, mySeq, err := t.claimNextSplit(ctx)
	if err != nil || split == nil {
		return err // nil is returned when n == 0; io.EOF is returned at end of pipe
	}
	defer split.Close()

	if t.opts.Transform == nil {
		return fmt.Errorf("transform: Transform is required")
	}

	pipeParams := PipeParams{
		Control: ctrl,
		InPipe:  t.inPipe,
		OutPipe: t.outPipe,
	}

	splitParams := SplitParams{
		Pipe:  pipeParams,
		Index: mySeq,
		Split: split,
	}

	if t.opts.BeginSplit != nil {
		if err := t.opts.BeginSplit(ctx, splitParams, state); err != nil {
			return fmt.Errorf("transform begin split: %w", err)
		}
	}

	if t.opts.DeferSplit != nil {
		defer t.opts.DeferSplit(ctx, splitParams, state)
	}

	consumeFn := func(elements []In) (int, error) {
		return split.Read(ctx, elements)
	}

	var splits []flowz.Split[Out]
	emitFn := func(batch []Out) error {
		if len(batch) == 0 {
			return nil
		}
		items := make([]Out, len(batch))
		copy(items, batch)
		sp := flowz.NewSliceSplit(items, t.ShouldOrderElements())
		splits = append(splits, sp)
		return nil
	}

	if err := t.opts.Transform(ctx, splitParams, state, consumeFn, emitFn); err != nil {
		return fmt.Errorf("transform: %w", err)
	}

	if t.opts.EndSplit != nil {
		if err := t.opts.EndSplit(ctx, splitParams, state); err != nil {
			return fmt.Errorf("transform end split: %w", err)
		}
	}

	if err := t.storeAndSend(ctx, mySeq, splits); err != nil {
		return err
	}

	return nil
}

// RunFinalize is called after all RunOne workers have completed, triggering EndTransform and DeferTransform,
// and closing the output pipe.
func (t *Transform[In, Out, S]) RunFinalize(ctx context.Context) (retErr error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	defer func() {
		if closeErr := t.writer.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("transform close writer: %w", closeErr)
		}
	}()

	pipeParams := PipeParams{
		Control: t.control,
		InPipe:  t.inPipe,
		OutPipe: t.outPipe,
	}

	if t.opts.DeferTransform != nil {
		defer t.opts.DeferTransform(ctx, pipeParams, t.state)
	}

	if t.shouldOrderSplits() && len(t.pending) > 0 {
		return fmt.Errorf("transform finalize: %d uncommitted pending splits remaining", len(t.pending))
	}

	if t.opts.EndTransform != nil {
		if err := t.opts.EndTransform(ctx, pipeParams, t.state); err != nil {
			return fmt.Errorf("transform end: %w", err)
		}
	}

	return nil
}
