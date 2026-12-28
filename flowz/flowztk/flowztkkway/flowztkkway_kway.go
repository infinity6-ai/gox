package flowztkkway

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmerge"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmergesplit"
	"github.com/infinity6-ai/gox/flowz/metric"
)

var (
	_ flowz.Pipe[any]  = (*kwayPipe[any])(nil)
	_ flowz.Pipe[any]  = (*emptyKWayPipe[any])(nil)
	_ flowz.Split[any] = (*kwaySplit[any])(nil)
	_ element.Sizer    = (*kwaySplit[any])(nil)
)

var (
	// ErrElementsNotOrdered is returned when an input pipe has IsElementsOrdered() == false.
	ErrElementsNotOrdered = errors.New("flowztkkway: elements are not ordered")

	// ErrSplitsNotStatic is returned when an input pipe has IsSplitsStatic() == false.
	ErrSplitsNotStatic = errors.New("flowztkkway: splits are not static")

	// ErrNilLessFunc is returned when Options.Less is nil.
	ErrNilLessFunc = errors.New("flowztkkway: Less function is required")
)

// Options configures the KWay merge stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// Less reports whether element a should be ordered before element b.
	Less func(a, b T) bool

	// BatchSize specifies chunk size pulled from each split when refilling head buffers.
	// Defaults to 64 if <= 0.
	BatchSize int
}

// KWay merges all splits of a single Pipe into a single globally sorted Pipe with exactly one Split.
// Preconditions:
//   - in.IsElementsOrdered() must be true, otherwise ErrElementsNotOrdered is returned.
//   - opts.Less must not be nil, otherwise ErrNilLessFunc is returned.
//
// Optimizations:
//   - If in.IsSplitsOrdered() is true, splits are already sequential partitions and are collapsed
//     via flowztkmergesplit.Single without heap overhead.
func KWay[T any](in flowz.Pipe[T], opts Options[T]) (flowz.Pipe[T], error) {
	if opts.Less == nil {
		return nil, ErrNilLessFunc
	}
	if !in.IsElementsOrdered() {
		return nil, fmt.Errorf("%w: pipe %q", ErrElementsNotOrdered, in.GetName())
	}
	if !in.IsSplitsStatic() {
		return nil, fmt.Errorf("%w: pipe %q splits are dynamic/rolling", ErrSplitsNotStatic, in.GetName())
	}

	if in.IsSplitsOrdered() {
		return flowztkmergesplit.SingleWithOptions([]flowz.Pipe[T]{in}, flowztkmergesplit.Options{
			Name: opts.Name,
		}), nil
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 64
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("kway(%s)", in.GetName())
	}

	return &kwayPipe[T]{
		in:        in,
		opts:      opts,
		name:      name,
		batchSize: batchSize,
	}, nil
}

// KWayN merges multiple input pipes into a single globally sorted Pipe with exactly one Split.
// Preconditions:
//   - All input pipes must have IsElementsOrdered() == true, otherwise ErrElementsNotOrdered is returned.
//   - opts.Less must not be nil, otherwise ErrNilLessFunc is returned.
func KWayN[T any](inputs []flowz.Pipe[T], opts Options[T]) (flowz.Pipe[T], error) {
	if opts.Less == nil {
		return nil, ErrNilLessFunc
	}
	if len(inputs) == 0 {
		name := opts.Name
		if name == "" {
			name = "kway_empty"
		}
		return &emptyKWayPipe[T]{name: name}, nil
	}
	if len(inputs) == 1 {
		return KWay(inputs[0], opts)
	}

	normalized := make([]flowz.Pipe[T], len(inputs))
	for i, in := range inputs {
		if !in.IsElementsOrdered() {
			return nil, fmt.Errorf("%w: input pipe %d (%q)", ErrElementsNotOrdered, i, in.GetName())
		}
		if !in.IsSplitsStatic() {
			return nil, fmt.Errorf("%w: input pipe %d (%q) splits are dynamic/rolling", ErrSplitsNotStatic, i, in.GetName())
		}
		if in.IsSplitsOrdered() {
			normalized[i] = flowztkmergesplit.Single(in)
		} else {
			p, err := KWay(in, opts)
			if err != nil {
				return nil, err
			}
			normalized[i] = p
		}
	}

	merged := flowztkmerge.Merge(normalized...)
	return KWay(merged, opts)
}

type kwayPipe[T any] struct {
	mu        sync.Mutex
	in        flowz.Pipe[T]
	opts      Options[T]
	name      string
	batchSize int
	emitted   bool
	metrics   metric.AtomicMetrics
}

func (p *kwayPipe[T]) GetName() string {
	return p.name
}

func (p *kwayPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.emitted {
		return optionalz.Present(0)
	}
	return optionalz.Present(1)
}

func (p *kwayPipe[T]) IsSplitsOrdered() bool {
	return true
}

func (p *kwayPipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *kwayPipe[T]) IsElementsOrdered() bool {
	return true
}

func (p *kwayPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *kwayPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.emitted {
		return 0
	}
	return 1
}

func (p *kwayPipe[T]) IsReadyToRead() int {
	return p.in.IsReadyToRead()
}

func (p *kwayPipe[T]) IsFull() bool {
	return p.in.IsFull()
}

func (p *kwayPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("kway pipe context: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.emitted {
		return 0, io.EOF
	}

	var inSplits []flowz.Split[T]
	for {
		var spBuf [8]flowz.Split[T]
		n, err := p.in.ReadSplits(ctx, spBuf[:])
		if n > 0 {
			inSplits = append(inSplits, spBuf[:n]...)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			for _, sp := range inSplits {
				_ = sp.Close()
			}
			return 0, fmt.Errorf("kway pipe read upstream splits: %w", err)
		}
	}

	p.emitted = true

	if len(inSplits) == 0 {
		return 0, io.EOF
	}

	if len(inSplits) == 1 {
		dst[0] = inSplits[0]
		p.metrics.ElementsOut.Add(1)
		return 1, nil
	}

	dst[0] = newKWaySplit(inSplits, p.opts.Less, p.batchSize, &p.metrics)
	p.metrics.ElementsOut.Add(1)
	return 1, nil
}

type splitBuffer[T any] struct {
	sp     flowz.Split[T]
	buf    []T
	cursor int
	count  int
	eof    bool
}

type heapEntry[T any] struct {
	val      T
	splitIdx int
}

type kwayHeap[T any] struct {
	entries []heapEntry[T]
	less    func(a, b T) bool
}

func (h kwayHeap[T]) Len() int           { return len(h.entries) }
func (h kwayHeap[T]) Less(i, j int) bool { return h.less(h.entries[i].val, h.entries[j].val) }
func (h kwayHeap[T]) Swap(i, j int)      { h.entries[i], h.entries[j] = h.entries[j], h.entries[i] }
func (h *kwayHeap[T]) Push(x any)        { h.entries = append(h.entries, x.(heapEntry[T])) }
func (h *kwayHeap[T]) Pop() any {
	old := h.entries
	n := len(old)
	x := old[n-1]
	h.entries = old[0 : n-1]
	return x
}

type kwaySplit[T any] struct {
	flowz.MemoryFetcher[T]
	mu        sync.Mutex
	splits    []splitBuffer[T]
	h         kwayHeap[T]
	batchSize int
	primed    bool
	closed    bool
	metrics   *metric.AtomicMetrics
}

func newKWaySplit[T any](splits []flowz.Split[T], less func(a, b T) bool, batchSize int, metrics *metric.AtomicMetrics) *kwaySplit[T] {
	buffers := make([]splitBuffer[T], len(splits))
	for i, sp := range splits {
		buffers[i] = splitBuffer[T]{
			sp:  sp,
			buf: make([]T, batchSize),
		}
	}
	s := &kwaySplit[T]{
		splits:    buffers,
		batchSize: batchSize,
		metrics:   metrics,
		h: kwayHeap[T]{
			entries: make([]heapEntry[T], 0, len(splits)),
			less:    less,
		},
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

func (s *kwaySplit[T]) nextItem(ctx context.Context, idx int) (T, bool, error) {
	var zero T
	sb := &s.splits[idx]
	if sb.cursor < sb.count {
		item := sb.buf[sb.cursor]
		sb.cursor++
		return item, true, nil
	}
	if sb.eof {
		return zero, false, io.EOF
	}

	n, err := sb.sp.Read(ctx, sb.buf, len(sb.buf))
	if n > 0 {
		sb.count = n
		sb.cursor = 1
		item := sb.buf[0]
		if err == io.EOF {
			sb.eof = true
			_ = sb.sp.Close()
		}
		return item, true, nil
	}
	if err == io.EOF {
		sb.eof = true
		_ = sb.sp.Close()
		return zero, false, io.EOF
	}
	if err != nil {
		return zero, false, fmt.Errorf("kway split refill %d: %w", idx, err)
	}
	return zero, false, nil
}

func (s *kwaySplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("kway fetch context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: kway fetch max exceeds out length")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, io.EOF
	}

	if !s.primed {
		heap.Init(&s.h)
		for i := 0; i < len(s.splits); i++ {
			val, ok, err := s.nextItem(ctx, i)
			if ok {
				heap.Push(&s.h, heapEntry[T]{val: val, splitIdx: i})
			} else if err != nil && err != io.EOF {
				return 0, fmt.Errorf("kway prime split %d: %w", i, err)
			}
		}
		s.primed = true
	}

	written := 0
	for written < max && s.h.Len() > 0 {
		top := heap.Pop(&s.h).(heapEntry[T])
		if out != nil {
			out[written] = top.val
		}
		written++
		if s.metrics != nil {
			s.metrics.ElementsOut.Add(1)
		}

		nextVal, ok, err := s.nextItem(ctx, top.splitIdx)
		if ok {
			heap.Push(&s.h, heapEntry[T]{val: nextVal, splitIdx: top.splitIdx})
		} else if err != nil && err != io.EOF {
			return written, fmt.Errorf("kway advance split %d: %w", top.splitIdx, err)
		}
	}

	if s.h.Len() == 0 {
		if written > 0 {
			return written, nil
		}
		return 0, io.EOF
	}

	return written, nil
}

func (s *kwaySplit[T]) ElementTotal() optionalz.Optional[int] {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := 0
	for _, sb := range s.splits {
		cnt, ok := sb.sp.ElementTotal().Get()
		if !ok {
			return optionalz.Empty[int]()
		}
		total += cnt
	}
	return optionalz.Present(total)
}

func (s *kwaySplit[T]) IsOrdered() bool {
	return true
}

func (s *kwaySplit[T]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	var firstErr error
	for i := range s.splits {
		if !s.splits[i].eof && s.splits[i].sp != nil {
			if err := s.splits[i].sp.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
			s.splits[i].eof = true
		}
	}
	if firstErr != nil {
		return fmt.Errorf("kway split close: %w", firstErr)
	}
	return nil
}

func (s *kwaySplit[T]) ByteSize() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	total := s.MemoryFetcher.ByteSize()
	for _, sb := range s.splits {
		if sizer, ok := sb.sp.(element.Sizer); ok {
			sz := sizer.ByteSize()
			if sz > 0 {
				total += sz
			}
		}
	}
	return total
}

type emptyKWayPipe[T any] struct {
	name string
}

func (e *emptyKWayPipe[T]) GetName() string {
	if e.name != "" {
		return e.name
	}
	return "kway_empty"
}

func (e *emptyKWayPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	return optionalz.Present(0)
}

func (e *emptyKWayPipe[T]) IsSplitsOrdered() bool {
	return true
}

func (e *emptyKWayPipe[T]) IsSplitsStatic() bool {
	return true
}

func (e *emptyKWayPipe[T]) IsElementsOrdered() bool {
	return true
}

func (e *emptyKWayPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return metric.TelemetrySnapshot{}
}

func (e *emptyKWayPipe[T]) IsReadyNewSplits() int {
	return 0
}

func (e *emptyKWayPipe[T]) IsReadyToRead() int {
	return 0
}

func (e *emptyKWayPipe[T]) IsFull() bool {
	return false
}

func (e *emptyKWayPipe[T]) ReadSplits(context.Context, []flowz.Split[T]) (int, error) {
	return 0, io.EOF
}
