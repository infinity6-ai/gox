package flowztkresplit

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/hashz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

var (
	_ task.Task            = (*Task[any])(nil)
	_ flowz.Pipe[any]      = (*resplitPipe[any])(nil)
	_ flowz.ReadinessAware = (*resplitPipe[any])(nil)
)

// Task coordinates the active re-partitioning of elements from inPipe into numSplits partition buckets.
type Task[T any] struct {
	task.Base
	inPipe        flowz.Pipe[T]
	numSplits     int
	opts          Options[T]
	outWriter     flowz.PipeWriter[T]
	outPipe       flowz.Pipe[T]
	pipeConfig    PipeConfig
	mu            sync.Mutex
	seq           int
	nextSeq       int
	pending       map[int][][]T
	globalBuckets [][]T
	metrics       metric.AtomicMetrics
}

// New creates a runnable resplit Task and its companion output Pipe emitting numSplits partitions.
func New[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}

	if opts.Route == nil {
		opts.Route = balanceRoute[T](numSplits)
	}

	name := opts.Name
	if name == "" {
		if in != nil {
			name = fmt.Sprintf("resplit(%s)", in.GetName())
		} else {
			name = "resplit"
		}
	}

	pw := flowz.NewPipe[T](flowz.BufferOptions{
		Name: name + "_out",
	})

	t := &Task[T]{
		inPipe:        in,
		numSplits:     numSplits,
		opts:          opts,
		outWriter:     pw,
		pending:       make(map[int][][]T),
		globalBuckets: make([][]T, numSplits),
	}
	t.SetName(name)

	rp := &resplitPipe[T]{
		task:  t,
		inner: pw.GetPipe(),
	}
	t.outPipe = rp

	return t, rp
}

// Resplit is an alias for New.
func Resplit[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	return New(in, numSplits, opts)
}

// ResplitBalance creates a resplit Task evenly distributing elements across numSplits in round-robin order.
func ResplitBalance[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = balanceRoute[T](numSplits)
	return New(in, numSplits, opts)
}

// ResplitRandom creates a resplit Task randomly assigning elements across numSplits.
func ResplitRandom[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = randomRoute[T](numSplits)
	return New(in, numSplits, opts)
}

// ResplitRandomWithSeed creates a resplit Task assigning elements across numSplits using a seeded pseudo-random generator.
func ResplitRandomWithSeed[T any](in flowz.Pipe[T], numSplits int, seed uint64, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = randomWithSeedRoute[T](numSplits, seed)
	return New(in, numSplits, opts)
}

// ResplitHash creates a resplit Task partitioning elements using HashKey with keyFn.
func ResplitHash[T any, K any](in flowz.Pipe[T], numSplits int, keyFn func(T) K, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = hashKeyRoute(numSplits, keyFn)
	return New(in, numSplits, opts)
}

// ResplitHashDirect creates a resplit Task partitioning elements by hashing elem directly using hashz.
func ResplitHashDirect[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = hashDirectRoute[T](numSplits)
	return New(in, numSplits, opts)
}

func balanceRoute[T any](numSplits int) RouteFunc[T] {
	var counter atomic.Uint64
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		idx := int((counter.Add(1) - 1) % uint64(numSplits))
		return idx, nil
	}
}

func randomRoute[T any](numSplits int) RouteFunc[T] {
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		return rand.IntN(numSplits), nil
	}
}

func randomWithSeedRoute[T any](numSplits int, seed uint64) RouteFunc[T] {
	var mu sync.Mutex
	rng := rand.New(rand.NewPCG(seed, seed^0x5555555555555555))
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		mu.Lock()
		idx := rng.IntN(numSplits)
		mu.Unlock()
		return idx, nil
	}
}

func hashDirectRoute[T any](numSplits int) RouteFunc[T] {
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		h, err := hashz.ComputeE(elem)
		if err != nil {
			return 0, fmt.Errorf("resplit hash: %w", err)
		}
		return int(h % uint64(numSplits)), nil
	}
}

func hashKeyRoute[T any, K any](numSplits int, keyFn func(T) K) RouteFunc[T] {
	if keyFn == nil {
		panic("flowztkresplit: keyFn must not be nil")
	}
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		key := keyFn(elem)
		h, err := hashz.ComputeE(key)
		if err != nil {
			return 0, fmt.Errorf("resplit hash key: %w", err)
		}
		return int(h % uint64(numSplits)), nil
	}
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness.
func (t *Task[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.inPipe == nil || t.outWriter.IsFull() {
		return 0
	}

	active := t.ActiveRoutines()
	ready := t.inPipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := t.inPipe.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1 // Claim EOF
		}
		return 0
	}
	target := t.opts.MaxConcurrency.Get(1, ready)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// RunBegin initializes stage-wide configuration via BeginPipe if provided.
func (t *Task[T]) RunBegin(ctx context.Context) error {
	if t.opts.BeginPipe != nil && t.inPipe != nil {
		cfg, err := t.opts.BeginPipe(ctx, t.inPipe)
		if err != nil {
			return fmt.Errorf("resplit begin pipe: %w", err)
		}
		t.mu.Lock()
		t.pipeConfig = cfg
		t.mu.Unlock()
	}
	return nil
}

func (t *Task[T]) claimNextSplit(ctx context.Context) (flowz.Split[T], int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	var splitBuf [1]flowz.Split[T]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		return nil, 0, fmt.Errorf("resplit read splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}

	split := splitBuf[0]
	mySeq := t.seq
	t.seq++
	return split, mySeq, nil
}

func (t *Task[T]) storeBuckets(mySeq int, localBuckets [][]T) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.pending[mySeq] = localBuckets

	for {
		buckets, found := t.pending[t.nextSeq]
		if !found {
			break
		}
		delete(t.pending, t.nextSeq)
		for i := 0; i < t.numSplits; i++ {
			t.globalBuckets[i] = append(t.globalBuckets[i], buckets[i]...)
			t.metrics.ElementsIn.Add(int64(len(buckets[i])))
		}
		t.nextSeq++
	}
}

// RunOne claims a single Split from the upstream pipe and partitions its elements.
func (t *Task[T]) RunOne(ctx context.Context) error {
	if t.Status() >= task.StatusFinalizing || t.inPipe == nil {
		return io.EOF
	}

	split, mySeq, err := t.claimNextSplit(ctx)
	if err != nil || split == nil {
		return err
	}
	defer split.Close()

	if t.opts.BeginSplit != nil {
		if _, bErr := t.opts.BeginSplit(ctx, split); bErr != nil {
			return fmt.Errorf("resplit begin split: %w", bErr)
		}
	}

	localBuckets := make([][]T, t.numSplits)
	batchSize := t.opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}
	buf := make([]T, batchSize)

	for {
		nr, rErr := split.Read(ctx, buf, len(buf))
		for i := 0; i < nr; i++ {
			elem := buf[i]
			target, routeErr := t.opts.Route(ctx, split, elem)
			if routeErr != nil {
				return fmt.Errorf("resplit route element: %w", routeErr)
			}
			if target < 0 || target >= t.numSplits {
				return fmt.Errorf("resplit: route returned partition index %d out of range [0, %d)", target, t.numSplits)
			}
			localBuckets[target] = append(localBuckets[target], elem)
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("resplit read split elements: %w", rErr)
		}
	}

	t.storeBuckets(mySeq, localBuckets)
	return nil
}

// RunFinalize flushes partitioned buckets as splits into the output pipe.
func (t *Task[T]) RunFinalize(ctx context.Context) error {
	t.mu.Lock()
	for len(t.pending) > 0 {
		buckets, found := t.pending[t.nextSeq]
		if !found {
			for seq, b := range t.pending {
				delete(t.pending, seq)
				for i := 0; i < t.numSplits; i++ {
					t.globalBuckets[i] = append(t.globalBuckets[i], b[i]...)
					t.metrics.ElementsIn.Add(int64(len(b[i])))
				}
			}
			break
		}
		delete(t.pending, t.nextSeq)
		for i := 0; i < t.numSplits; i++ {
			t.globalBuckets[i] = append(t.globalBuckets[i], buckets[i]...)
			t.metrics.ElementsIn.Add(int64(len(buckets[i])))
		}
		t.nextSeq++
	}

	buckets := make([][]T, t.numSplits)
	for i := 0; i < t.numSplits; i++ {
		buckets[i] = t.globalBuckets[i]
		t.globalBuckets[i] = nil
	}
	pipeConfig := t.pipeConfig
	t.mu.Unlock()

	emitEmpty := true
	if t.opts.EmitEmptySplits != nil {
		emitEmpty = *t.opts.EmitEmptySplits
	}

	elementsOrdered := true
	if pipeConfig.ElementsOrdered.IsPresent() {
		elementsOrdered = pipeConfig.ElementsOrdered.Must()
	} else if t.inPipe != nil {
		elementsOrdered = t.inPipe.IsElementsOrdered()
	}

	splitsToSend := make([]flowz.Split[T], 0, t.numSplits)
	for i := 0; i < t.numSplits; i++ {
		items := buckets[i]
		if len(items) == 0 && !emitEmpty {
			continue
		}
		sp := flowz.NewSliceSplit(items, elementsOrdered)
		splitsToSend = append(splitsToSend, sp)
		t.metrics.ElementsOut.Add(int64(len(items)))
	}

	if len(splitsToSend) > 0 {
		if _, err := t.outWriter.SendSplits(ctx, splitsToSend); err != nil {
			return fmt.Errorf("resplit send splits: %w", err)
		}
	}

	if err := t.outWriter.Close(); err != nil {
		return fmt.Errorf("resplit close writer: %w", err)
	}

	return nil
}

// StageSnapshot captures stage-level telemetry.
func (t *Task[T]) StageSnapshot() metric.StageSnapshot {
	snap := t.outPipe.GetMetrics()
	snap.ElementsIn = t.metrics.ElementsIn.Load()
	snap.ElementsOut = t.metrics.ElementsOut.Load()
	return metric.NewStageSnapshot(t.Name(), snap)
}

// resplitPipe wraps the underlying buffer pipe to expose accurate partition metadata.
type resplitPipe[T any] struct {
	task  *Task[T]
	inner flowz.Pipe[T]
}

func (p *resplitPipe[T]) GetName() string {
	return p.inner.GetName()
}

func (p *resplitPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.inner.GetMetrics()
}

func (p *resplitPipe[T]) IsReadyNewSplits() int {
	return p.inner.IsReadyNewSplits()
}

func (p *resplitPipe[T]) IsReadyToRead() int {
	return p.inner.IsReadyToRead()
}

func (p *resplitPipe[T]) IsFull() bool {
	return p.inner.IsFull()
}

func (p *resplitPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	return p.inner.ReadSplits(ctx, dst)
}

func (p *resplitPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.task.mu.Lock()
	defer p.task.mu.Unlock()
	return optionalz.Present(p.task.numSplits)
}

func (p *resplitPipe[T]) IsSplitsOrdered() bool {
	p.task.mu.Lock()
	defer p.task.mu.Unlock()
	if p.task.pipeConfig.SplitsOrdered.IsPresent() {
		return p.task.pipeConfig.SplitsOrdered.Must()
	}
	return true
}

func (p *resplitPipe[T]) IsSplitsStatic() bool {
	p.task.mu.Lock()
	defer p.task.mu.Unlock()
	if p.task.pipeConfig.SplitsStatic.IsPresent() {
		return p.task.pipeConfig.SplitsStatic.Must()
	}
	return true
}

func (p *resplitPipe[T]) IsElementsOrdered() bool {
	p.task.mu.Lock()
	defer p.task.mu.Unlock()
	if p.task.pipeConfig.ElementsOrdered.IsPresent() {
		return p.task.pipeConfig.ElementsOrdered.Must()
	}
	if p.task.inPipe != nil {
		return p.task.inPipe.IsElementsOrdered()
	}
	return true
}
