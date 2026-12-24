package flowztkproduce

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

// Producer is an active source task that parallelizes split generation from source state S
// and emits streamed splits into an asynchronous, backpressured Pipe.
// It implements task.Task for execution within the central capacity scheduler.
type Producer[T any, S any, D any] struct {
	task.Base
	mu          sync.Mutex
	opts        Options[T, S, D]
	writer      flowz.PipeWriter[T]
	pipe        flowz.Pipe[T]
	control     Control
	source      S
	initialized bool
	exhausted   bool
	seq         int
	nextSeq     int
	pending     map[int][]flowz.Split[T]
}

type producerPipe[T any, S any, D any] struct {
	flowz.Pipe[T]
	producer *Producer[T, S, D]
}

func (p *producerPipe[T, S, D]) IsSplitsOrdered() bool {
	p.producer.mu.Lock()
	defer p.producer.mu.Unlock()
	return p.producer.control.SplitsOrdered
}

func (p *producerPipe[T, S, D]) IsElementsOrdered() bool {
	p.producer.mu.Lock()
	defer p.producer.mu.Unlock()
	return p.producer.control.ElementsOrdered
}

func (p *producerPipe[T, S, D]) ReadyNewSplits() int {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.ReadyNewSplits()
	}
	return 1
}

func (p *producerPipe[T, S, D]) ReadyToRead() int {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.ReadyToRead()
	}
	return 1
}

func (p *producerPipe[T, S, D]) IsFull() bool {
	if ra, ok := p.Pipe.(flowz.ReadinessAware); ok {
		return ra.IsFull()
	}
	return false
}

// New creates a new Producer source task and returns the task and its read-only output Pipe.
func New[T any, S any, D any](opts Options[T, S, D]) (*Producer[T, S, D], flowz.Pipe[T]) {
	minBytes := opts.DefaultControl.BufferMinBytes
	if minBytes <= 0 {
		minBytes = 64 * 1024
	}
	maxBytes := opts.DefaultControl.BufferMaxBytes
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}

	pw := flowz.NewPipe[T](flowz.BufferOptions{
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

	p := &Producer[T, S, D]{
		opts:    opts,
		writer:  pw,
		control: ctrl,
		pending: make(map[int][]flowz.Split[T]),
	}
	p.SetName("produce")

	wrapper := &producerPipe[T, S, D]{
		Pipe:     pw.Pipe(),
		producer: p,
	}
	p.pipe = wrapper

	return p, wrapper
}

// Collect is a one-line execution helper that registers a Producer and a Collector on the output pipe,
// executes the scheduler, and returns all produced elements.
func Collect[T any, S any, D any](
	ctx context.Context,
	opts Options[T, S, D],
	schedOpts scheduler.Options,
) ([]T, error) {
	prod, pipe := New(opts)
	collector := flowztkcollect.New(pipe)
	sched := scheduler.New(schedOpts)
	sched.Register(prod)
	sched.Register(collector)
	if err := sched.Run(ctx); err != nil {
		return nil, fmt.Errorf("produce collect run: %w", err)
	}
	return collector.Items(), nil
}

// Pipe returns the read-only output Pipe.
func (p *Producer[T, S, D]) Pipe() flowz.Pipe[T] {
	return p.pipe
}

// Control returns a snapshot of the active stage control configuration.
func (p *Producer[T, S, D]) Control() Control {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.control
}

// RunBegin initializes the master source object before any worker is dispatched.
func (p *Producer[T, S, D]) RunBegin(ctx context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.initSource(ctx)
}

func (p *Producer[T, S, D]) initSource(ctx context.Context) error {
	if p.initialized {
		return nil
	}
	if p.opts.BeginProduce == nil {
		return fmt.Errorf("producer begin produce: BeginProduce is required")
	}

	src, ctrl, err := p.opts.BeginProduce(ctx)
	if err != nil {
		return fmt.Errorf("producer begin produce: %w", err)
	}
	p.source = src

	if ctrl == (Control{}) && p.opts.DefaultControl != (Control{}) {
		ctrl = p.opts.DefaultControl
	}
	if ctrl.MaxPendingSplits <= 0 {
		if !ctrl.MaxConcurrency.IsNull() {
			ctrl.MaxPendingSplits = int(ctrl.MaxConcurrency) * 2
		} else {
			ctrl.MaxPendingSplits = 64
		}
	}
	p.control = ctrl
	if ctrl.TotalElements > 0 {
		p.writer.SetTotalElements(ctrl.TotalElements)
	}
	if ctrl.TotalWork > 0 {
		p.writer.SetTotalWork(ctrl.TotalWork)
	}
	p.initialized = true
	return nil
}

func (p *Producer[T, S, D]) routineDemandParams() (exhausted bool, atPendingLimit bool, maxConcurrency flowz.Concurrency) {
	p.mu.Lock()
	defer p.mu.Unlock()
	atPending := p.control.SplitsOrdered && len(p.pending) >= p.control.MaxPendingSplits
	return p.exhausted, atPending, p.control.MaxConcurrency
}

// RoutineDemand advertises worker demand to the scheduler based on downstream buffer capacity.
func (p *Producer[T, S, D]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || p.Status() >= task.StatusFinalizing || p.writer == nil || p.writer.IsFull() {
		return 0
	}

	exhausted, atPendingLimit, maxConcurrency := p.routineDemandParams()
	if exhausted || atPendingLimit {
		return 0
	}

	active := p.ActiveRoutines()
	target := maxConcurrency.Get(1, 4)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// storeAndSend handles split accumulation completion. If split ordering is relaxed, it sends
// splits immediately. If ordering is enforced, it resequences splits by sequence ID and sends contiguous runs.
func (p *Producer[T, S, D]) storeAndSend(ctx context.Context, mySeq int, splits []flowz.Split[T]) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.control.SplitsOrdered {
		if len(splits) > 0 {
			if _, err := p.writer.SendSplits(ctx, splits); err != nil {
				return fmt.Errorf("producer send splits: %w", err)
			}
		}
		return nil
	}

	p.pending[mySeq] = splits

	for {
		batch, found := p.pending[p.nextSeq]
		if !found {
			break
		}
		delete(p.pending, p.nextSeq)
		p.nextSeq++

		if len(batch) > 0 {
			if _, err := p.writer.SendSplits(ctx, batch); err != nil {
				return fmt.Errorf("producer send splits: %w", err)
			}
		}
	}

	return nil
}

func (p *Producer[T, S, D]) claimNextDescriptor(ctx context.Context) (D, int, PipeParams, Control, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var zero D
	if !p.initialized {
		if err := p.initSource(ctx); err != nil {
			return zero, 0, PipeParams{}, Control{}, err
		}
	}
	if p.exhausted {
		return zero, 0, PipeParams{}, Control{}, io.EOF
	}

	pipeParams := PipeParams{
		Control: p.control,
		Pipe:    p.pipe,
	}

	if p.opts.NextSplit == nil {
		return zero, 0, PipeParams{}, Control{}, fmt.Errorf("producer next split: NextSplit is required")
	}

	desc, hasNext, err := p.opts.NextSplit(ctx, pipeParams, p.source)
	if err != nil {
		return zero, 0, PipeParams{}, Control{}, fmt.Errorf("producer next split: %w", err)
	}
	if !hasNext {
		p.exhausted = true
		return zero, 0, PipeParams{}, Control{}, io.EOF
	}

	mySeq := p.seq
	p.seq++
	return desc, mySeq, pipeParams, p.control, nil
}

// RunOne executes one step of peeling off a descriptor and generating elements into splits.
func (p *Producer[T, S, D]) RunOne(ctx context.Context) error {
	if p.Status() >= task.StatusFinalizing || p.writer == nil {
		return io.EOF
	}

	desc, mySeq, pipeParams, ctrl, err := p.claimNextDescriptor(ctx)
	if err != nil {
		return err
	}

	if p.opts.Produce == nil {
		return fmt.Errorf("producer produce: Produce is required")
	}

	splitParams := SplitParams{
		Pipe:  pipeParams,
		Index: mySeq,
	}

	if p.opts.DeferSplit != nil {
		defer p.opts.DeferSplit(ctx, splitParams, desc)
	}

	var splits []flowz.Split[T]
	emitFn := func(batch []T) error {
		if len(batch) == 0 {
			return nil
		}
		items := make([]T, len(batch))
		copy(items, batch)
		sp := flowz.NewSliceSplit(items, ctrl.ElementsOrdered)
		splits = append(splits, sp)
		return nil
	}

	if err := p.opts.Produce(ctx, splitParams, desc, emitFn); err != nil {
		return fmt.Errorf("producer produce: %w", err)
	}

	if p.opts.EndSplit != nil {
		if err := p.opts.EndSplit(ctx, splitParams, desc); err != nil {
			return fmt.Errorf("producer end split: %w", err)
		}
	}

	if err := p.storeAndSend(ctx, mySeq, splits); err != nil {
		return err
	}

	return nil
}

// RunFinalize is called after all RunOne workers have completed, triggering EndProduce and DeferProduce, and closing the output pipe.
func (p *Producer[T, S, D]) RunFinalize(ctx context.Context) (retErr error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	defer func() {
		if closeErr := p.writer.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("producer close writer: %w", closeErr)
		}
	}()

	pipeParams := PipeParams{
		Control: p.control,
		Pipe:    p.pipe,
	}

	if p.opts.DeferProduce != nil {
		defer p.opts.DeferProduce(ctx, pipeParams, p.source)
	}

	if p.control.SplitsOrdered && len(p.pending) > 0 {
		return fmt.Errorf("producer finalize: %d uncommitted pending splits remaining", len(p.pending))
	}

	if p.opts.EndProduce != nil {
		if err := p.opts.EndProduce(ctx, pipeParams, p.source); err != nil {
			return fmt.Errorf("producer end produce: %w", err)
		}
	}

	return nil
}
