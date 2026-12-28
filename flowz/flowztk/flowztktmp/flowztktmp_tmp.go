// Package flowztktmp provides an active staging task that drains an input Pipe
// into temporary storage (in-memory or disk-spilled) and produces a replayable Factory.
package flowztktmp

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

var (
	// ErrMemoryLimitExceeded is returned when staging data in memory exceeds MaxMemory and DisableDisk is true.
	ErrMemoryLimitExceeded = errors.New("memory limit exceeded")

	// ErrInvalidOptions is returned when provided Options violate configuration constraints.
	ErrInvalidOptions = errors.New("invalid options")

	// ErrNotReady is returned when attempting to create a Pipe before the staging task has completed.
	ErrNotReady = errors.New("factory not ready: task staging in progress or failed")

	// ErrClosed is returned when attempting to create a Pipe from a closed Factory.
	ErrClosed = errors.New("factory is closed")
)

// Options configures the flowztktmp staging task.
type Options[T any] struct {
	// MaxMemory specifies the maximum byte budget in RAM before spilling to disk.
	// 0 means disk only (all splits streamed directly to temporary files).
	MaxMemory int64

	// DisableDisk prevents spilling to disk. If data exceeds MaxMemory, staging returns ErrMemoryLimitExceeded.
	DisableDisk bool

	// TempDir specifies the root directory for temporary split files (defaults to os.TempDir()).
	TempDir string

	// Codec serializes and deserializes elements when spilling to disk.
	// If nil, element.DefaultCodec[T]() is used.
	Codec element.Codec[T]

	// BatchSize specifies the element chunk buffer size when reading splits. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain splits concurrently.
	// Defaults to unconstrained (deferring to scheduler capacity).
	MaxConcurrency flowz.Concurrency
}

// Factory provides replayable access to staged splits and elements.
type Factory[T any] interface {
	io.Closer

	// NewPipe returns a fresh Pipe[T] reproducing all original splits and elements in order.
	NewPipe() (flowz.Pipe[T], error)

	// SplitTotal returns the total count of staged splits.
	SplitTotal() int

	// ElementTotal returns the total count of staged elements across all splits.
	ElementTotal() int

	// ByteSize returns the total byte size staged across all splits.
	ByteSize() int64

	// IsOnDisk reports whether staged data was spilled to disk.
	IsOnDisk() bool
}

// Task is a runnable pipeline stage that drains inPipe into temporary storage.
type Task[T any] struct {
	task.Base
	inPipe         flowz.Pipe[T]
	opts           Options[T]
	codec          element.Codec[T]
	batchSize      int
	maxConcurrency flowz.Concurrency

	mu            sync.Mutex
	seq           int
	inFlight      int
	splits        []*stagedSplit[T]
	stagedBytes   int64
	totalElements int
	onDisk        bool
	tmpDir        string
	ready         bool
	failed        bool
	splitsOrdered bool
	elemOrdered   bool
	factory       *tmpFactory[T]
}

type stagedSplit[T any] struct {
	seq       int
	elemCount int
	byteSize  int64
	ordered   bool
	items     []T
	filePath  string
}

// New constructs a Task and its companion Factory attached to inPipe.
func New[T any](in flowz.Pipe[T], opts Options[T]) (*Task[T], Factory[T], error) {
	if in == nil {
		return nil, nil, fmt.Errorf("%w: inPipe cannot be nil", ErrInvalidOptions)
	}
	if opts.MaxMemory < 0 {
		return nil, nil, fmt.Errorf("%w: MaxMemory cannot be negative", ErrInvalidOptions)
	}
	if opts.MaxMemory == 0 && opts.DisableDisk {
		return nil, nil, fmt.Errorf("%w: cannot set DisableDisk=true when MaxMemory is 0", ErrInvalidOptions)
	}

	codec := opts.Codec
	if codec == nil {
		codec = element.DefaultCodec[T]()
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}

	onDisk := opts.MaxMemory == 0
	var tmpDir string
	if onDisk {
		td, err := os.MkdirTemp(opts.TempDir, "flowztktmp-*")
		if err != nil {
			return nil, nil, fmt.Errorf("create temp dir: %w", err)
		}
		tmpDir = td
	}

	t := &Task[T]{
		inPipe:         in,
		opts:           opts,
		codec:          codec,
		batchSize:      batchSize,
		maxConcurrency: opts.MaxConcurrency,
		onDisk:         onDisk,
		tmpDir:         tmpDir,
		splitsOrdered:  in.IsSplitsOrdered(),
		elemOrdered:    in.IsElementsOrdered(),
	}

	fact := &tmpFactory[T]{
		task:  t,
		codec: codec,
	}
	t.factory = fact

	return t, fact, nil
}

// Stage is a one-line execution helper that registers a Task on inPipe,
// executes the scheduler to completion, and returns the resulting Factory[T].
func Stage[T any](ctx context.Context, in flowz.Pipe[T], opts Options[T], schedOpts scheduler.Options) (Factory[T], error) {
	taskStage, factory, err := New(in, opts)
	if err != nil {
		return nil, fmt.Errorf("create tmp task: %w", err)
	}

	sched := scheduler.New(schedOpts)
	sched.Register(taskStage)
	if err := sched.Run(ctx); err != nil {
		_ = factory.Close()
		return nil, fmt.Errorf("stage run: %w", err)
	}

	return factory, nil
}

// Factory returns the companion Factory for this staging task.
func (t *Task[T]) Factory() Factory[T] {
	return t.factory
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness.
func (t *Task[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.inPipe == nil {
		return 0
	}

	t.mu.Lock()
	failed := t.failed
	t.mu.Unlock()
	if failed {
		return 0
	}

	active := t.ActiveRoutines()
	ready := t.inPipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := t.inPipe.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1 // Claim EOF worker
		}
		return 0
	}

	target := t.maxConcurrency.Get(1, ready)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// claimNextSplit safely acquires the next split from inPipe with a sequence ticket.
func (t *Task[T]) claimNextSplit(ctx context.Context) (flowz.Split[T], int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.failed {
		return nil, 0, io.EOF
	}

	var splitBuf [1]flowz.Split[T]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		t.failed = true
		return nil, 0, fmt.Errorf("read upstream splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}

	split := splitBuf[0]
	mySeq := t.seq
	t.seq++
	t.inFlight++
	return split, mySeq, nil
}

// RunOne drains a single claimed Split into memory or disk storage.
func (t *Task[T]) RunOne(ctx context.Context) error {
	if t.Status() >= task.StatusFinalizing || t.inPipe == nil {
		return io.EOF
	}

	split, mySeq, err := t.claimNextSplit(ctx)
	if err != nil || split == nil {
		return err
	}
	defer split.Close()

	writer := newSplitWriter(t, mySeq, split.IsOrdered())
	defer writer.cleanupOnError()

	buf := make([]T, t.batchSize)
	for {
		if ctx.Err() != nil {
			t.markFailed()
			return ctx.Err()
		}

		readCount, rErr := split.Read(ctx, buf, len(buf))
		for i := 0; i < readCount; i++ {
			if wErr := writer.writeElement(buf[i]); wErr != nil {
				t.markFailed()
				return fmt.Errorf("write staged element: %w", wErr)
			}
		}

		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			t.markFailed()
			return fmt.Errorf("read split elements: %w", rErr)
		}
	}

	staged, fErr := writer.finish()
	if fErr != nil {
		t.markFailed()
		return fmt.Errorf("finish staged split: %w", fErr)
	}

	t.commitSplit(staged)
	return nil
}

func (t *Task[T]) markFailed() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.failed = true
}

func (t *Task[T]) isOnDisk() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.onDisk
}

func (t *Task[T]) getTmpDir() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tmpDir
}

// addMemory tracks in-memory byte allocations and triggers spilling when exceeding MaxMemory.
func (t *Task[T]) addMemory(delta int64) (shouldSpill bool, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.onDisk {
		return false, nil
	}

	if t.stagedBytes+delta > t.opts.MaxMemory {
		if t.opts.DisableDisk {
			t.failed = true
			return false, fmt.Errorf("%w: staged bytes %d + delta %d exceeds max %d", ErrMemoryLimitExceeded, t.stagedBytes, delta, t.opts.MaxMemory)
		}
		if sErr := t.spillToDiskLocked(); sErr != nil {
			t.failed = true
			return false, fmt.Errorf("spill to disk: %w", sErr)
		}
		return true, nil
	}

	t.stagedBytes += delta
	return false, nil
}

func (t *Task[T]) spillToDiskLocked() error {
	t.onDisk = true
	if t.tmpDir == "" {
		td, err := os.MkdirTemp(t.opts.TempDir, "flowztktmp-*")
		if err != nil {
			return fmt.Errorf("create temp dir for spill: %w", err)
		}
		t.tmpDir = td
	}

	for _, sp := range t.splits {
		if sp != nil && sp.filePath == "" && len(sp.items) > 0 {
			if err := t.flushSplitToDisk(sp); err != nil {
				return fmt.Errorf("flush split %d to disk: %w", sp.seq, err)
			}
		}
	}

	t.stagedBytes = 0
	return nil
}

func (t *Task[T]) flushSplitToDisk(sp *stagedSplit[T]) (retErr error) {
	filePath := filepath.Join(t.tmpDir, fmt.Sprintf("split_%d.tmp", sp.seq))
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("create flush split file: %w", err)
	}
	defer func() {
		if cErr := f.Close(); cErr != nil && retErr == nil {
			retErr = fmt.Errorf("close flushed split file: %w", cErr)
		}
	}()

	bw := bufio.NewWriter(f)
	var scratch []byte
	var writtenBytes int64
	for _, item := range sp.items {
		enc, n, wErr := writeElement(bw, t.codec, item, scratch)
		if wErr != nil {
			return fmt.Errorf("flush write element: %w", wErr)
		}
		scratch = enc
		writtenBytes += int64(n)
	}

	if err := bw.Flush(); err != nil {
		return fmt.Errorf("flush split writer: %w", err)
	}

	sp.filePath = filePath
	sp.items = nil
	sp.byteSize = writtenBytes
	return nil
}

func (t *Task[T]) commitSplit(sp *stagedSplit[T]) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.onDisk && sp.filePath == "" && len(sp.items) > 0 {
		_ = t.flushSplitToDisk(sp)
	}

	for len(t.splits) <= sp.seq {
		t.splits = append(t.splits, nil)
	}
	t.splits[sp.seq] = sp
	t.inFlight--
	t.totalElements += sp.elemCount
}

// RunFinalize is called once by the Scheduler when staging is complete.
func (t *Task[T]) RunFinalize(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.failed || ctx.Err() != nil {
		if t.tmpDir != "" {
			_ = os.RemoveAll(t.tmpDir)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}

	t.ready = true
	t.factory.splits = t.splits
	t.factory.totalElements = t.totalElements
	t.factory.onDisk = t.onDisk
	t.factory.tmpDir = t.tmpDir
	t.factory.splitsOrdered = t.splitsOrdered
	t.factory.elemOrdered = t.elemOrdered
	t.factory.ready = true

	return nil
}

// workerSplitWriter manages element writes for a single split.
type workerSplitWriter[T any] struct {
	task      *Task[T]
	seq       int
	ordered   bool
	items     []T
	file      *os.File
	bufWriter *bufio.Writer
	elemCount int
	byteSize  int64
	scratch   []byte
	filePath  string
	succeeded bool
}

func newSplitWriter[T any](t *Task[T], seq int, ordered bool) *workerSplitWriter[T] {
	return &workerSplitWriter[T]{
		task:    t,
		seq:     seq,
		ordered: ordered,
	}
}

func (w *workerSplitWriter[T]) writeElement(val T) error {
	if w.file != nil {
		enc, n, err := writeElement(w.bufWriter, w.task.codec, val, w.scratch)
		if err != nil {
			return fmt.Errorf("write element to disk: %w", err)
		}
		w.scratch = enc
		w.elemCount++
		w.byteSize += int64(n)
		return nil
	}

	if w.task.isOnDisk() {
		if err := w.switchToDisk(); err != nil {
			return fmt.Errorf("switch to disk: %w", err)
		}
		enc, n, err := writeElement(w.bufWriter, w.task.codec, val, w.scratch)
		if err != nil {
			return fmt.Errorf("write element to disk after switch: %w", err)
		}
		w.scratch = enc
		w.elemCount++
		w.byteSize += int64(n)
		return nil
	}

	sz := element.SizeOf(val)
	if sz <= 0 {
		sz = 1
	}

	shouldSpill, err := w.task.addMemory(int64(sz))
	if err != nil {
		return err
	}

	if shouldSpill {
		if err := w.switchToDisk(); err != nil {
			return fmt.Errorf("switch to disk: %w", err)
		}
		enc, n, err := writeElement(w.bufWriter, w.task.codec, val, w.scratch)
		if err != nil {
			return fmt.Errorf("write element to disk after spill: %w", err)
		}
		w.scratch = enc
		w.elemCount++
		w.byteSize += int64(n)
		return nil
	}

	w.items = append(w.items, val)
	w.elemCount++
	w.byteSize += int64(sz)
	return nil
}

func (w *workerSplitWriter[T]) switchToDisk() error {
	filePath := filepath.Join(w.task.getTmpDir(), fmt.Sprintf("split_%d.tmp", w.seq))
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("create split file: %w", err)
	}
	w.file = f
	w.bufWriter = bufio.NewWriter(f)
	w.filePath = filePath

	var writtenBytes int64
	for _, item := range w.items {
		enc, n, err := writeElement(w.bufWriter, w.task.codec, item, w.scratch)
		if err != nil {
			_ = f.Close()
			return fmt.Errorf("write existing item to file: %w", err)
		}
		w.scratch = enc
		writtenBytes += int64(n)
	}
	w.items = nil
	w.byteSize = writtenBytes
	return nil
}

func (w *workerSplitWriter[T]) finish() (*stagedSplit[T], error) {
	if w.file != nil {
		if err := w.bufWriter.Flush(); err != nil {
			_ = w.file.Close()
			return nil, fmt.Errorf("flush split file: %w", err)
		}
		if err := w.file.Close(); err != nil {
			return nil, fmt.Errorf("close split file: %w", err)
		}
		w.succeeded = true
		return &stagedSplit[T]{
			seq:       w.seq,
			elemCount: w.elemCount,
			byteSize:  w.byteSize,
			ordered:   w.ordered,
			filePath:  w.filePath,
		}, nil
	}

	w.succeeded = true
	return &stagedSplit[T]{
		seq:       w.seq,
		elemCount: w.elemCount,
		byteSize:  w.byteSize,
		ordered:   w.ordered,
		items:     w.items,
	}, nil
}

func (w *workerSplitWriter[T]) cleanupOnError() {
	if !w.succeeded && w.file != nil {
		_ = w.file.Close()
		if w.filePath != "" {
			_ = os.Remove(w.filePath)
		}
	}
}

// writeElement encodes val with length prefix framing.
func writeElement[T any](w io.Writer, codec element.Codec[T], val T, scratch []byte) ([]byte, int, error) {
	enc, err := codec.Encode(val, scratch[:0])
	if err != nil {
		return scratch, 0, fmt.Errorf("encode element: %w", err)
	}

	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(enc)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return scratch, 0, fmt.Errorf("write length prefix: %w", err)
	}
	if _, err := w.Write(enc); err != nil {
		return scratch, 0, fmt.Errorf("write element payload: %w", err)
	}
	return enc, 4 + len(enc), nil
}

// readElement decodes one length-prefixed element from r.
func readElement[T any](r io.Reader, codec element.Codec[T], buf *[]byte) (T, int, error) {
	var zero T
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return zero, 0, err
	}

	length := binary.BigEndian.Uint32(lenBuf[:])
	if int(length) > cap(*buf) {
		*buf = make([]byte, length)
	} else {
		*buf = (*buf)[:length]
	}

	if _, err := io.ReadFull(r, *buf); err != nil {
		return zero, 0, fmt.Errorf("read element payload: %w", err)
	}

	val, err := codec.Decode(*buf)
	if err != nil {
		return zero, 0, fmt.Errorf("decode element: %w", err)
	}
	return val, 4 + int(length), nil
}

// tmpFactory provides replayable Pipe instances from staged data.
type tmpFactory[T any] struct {
	mu            sync.Mutex
	task          *Task[T]
	codec         element.Codec[T]
	splits        []*stagedSplit[T]
	totalElements int
	onDisk        bool
	tmpDir        string
	splitsOrdered bool
	elemOrdered   bool
	ready         bool
	closed        bool
}

func (f *tmpFactory[T]) SplitTotal() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.splits)
}

func (f *tmpFactory[T]) ElementTotal() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.totalElements
}

func (f *tmpFactory[T]) ByteSize() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, sp := range f.splits {
		if sp != nil {
			total += sp.byteSize
		}
	}
	return total
}

func (f *tmpFactory[T]) IsOnDisk() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.onDisk
}

func (f *tmpFactory[T]) NewPipe() (flowz.Pipe[T], error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return nil, ErrClosed
	}
	if !f.ready {
		return nil, ErrNotReady
	}

	p := &stagedPipe[T]{
		factory:         f,
		splitsOrdered:   f.splitsOrdered,
		elementsOrdered: f.elemOrdered,
	}
	p.metrics.ElementsIn.Store(int64(f.totalElements))
	p.metrics.SetTotalElements(int64(f.totalElements))
	return p, nil
}

func (f *tmpFactory[T]) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return nil
	}
	f.closed = true

	if f.tmpDir != "" {
		if err := os.RemoveAll(f.tmpDir); err != nil {
			return fmt.Errorf("remove tmp dir: %w", err)
		}
	}
	f.splits = nil
	return nil
}

// stagedPipe streams staged splits to downstream consumers.
type stagedPipe[T any] struct {
	mu              sync.Mutex
	factory         *tmpFactory[T]
	cursor          int
	splitsOrdered   bool
	elementsOrdered bool
	metrics         metric.AtomicMetrics
}

func (p *stagedPipe[T]) GetName() string {
	return "flowztktmp_pipe"
}

func (p *stagedPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("staged pipe read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cursor >= len(p.factory.splits) {
		return 0, io.EOF
	}

	n := 0
	for n < len(dst) && p.cursor < len(p.factory.splits) {
		sp := p.factory.splits[p.cursor]
		if sp == nil {
			p.cursor++
			continue
		}

		if sp.filePath != "" {
			ds, err := newDiskSplit(sp.filePath, sp.elemCount, sp.ordered, p.factory.codec)
			if err != nil {
				return n, fmt.Errorf("open disk split: %w", err)
			}
			dst[n] = ds
		} else {
			dst[n] = flowz.NewSliceSplit(sp.items, sp.ordered)
		}

		p.cursor++
		n++
		p.metrics.ElementsOut.Add(int64(sp.elemCount))
	}

	return n, nil
}

func (p *stagedPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.factory.splits) - p.cursor
	if rem < 0 {
		rem = 0
	}
	return optionalz.Present(rem)
}

func (p *stagedPipe[T]) IsSplitsOrdered() bool {
	return p.splitsOrdered
}

func (p *stagedPipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *stagedPipe[T]) IsElementsOrdered() bool {
	return p.elementsOrdered
}

func (p *stagedPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *stagedPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.factory.splits) - p.cursor
	if rem <= 0 {
		return 0
	}
	return rem
}

func (p *stagedPipe[T]) IsReadyToRead() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := 0
	for i := p.cursor; i < len(p.factory.splits); i++ {
		if p.factory.splits[i] != nil {
			rem += p.factory.splits[i].elemCount
		}
	}
	return rem
}

func (p *stagedPipe[T]) IsFull() bool {
	return false
}

// diskSplit reads staged elements from an individual split file.
type diskSplit[T any] struct {
	*flowz.MemoryFetcher[T]
	file       *os.File
	reader     *bufio.Reader
	codec      element.Codec[T]
	scratch    []byte
	elemTotal  int
	elemRemain int
	ordered    bool
	closeOnce  sync.Once
	closeErr   error
}

func newDiskSplit[T any](path string, elemTotal int, ordered bool, codec element.Codec[T]) (*diskSplit[T], error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open split file %s: %w", path, err)
	}

	ds := &diskSplit[T]{
		file:       f,
		reader:     bufio.NewReader(f),
		codec:      codec,
		elemTotal:  elemTotal,
		elemRemain: elemTotal,
		ordered:    ordered,
	}
	ds.MemoryFetcher = flowz.NewMemoryFetcher(ds.fetch)
	return ds, nil
}

func (d *diskSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("disk split fetch context: %w", err)
	}

	n := 0
	for n < max {
		val, _, err := readElement(d.reader, d.codec, &d.scratch)
		if err == io.EOF {
			if n > 0 {
				return n, nil
			}
			return 0, io.EOF
		}
		if err != nil {
			return n, fmt.Errorf("disk split read element: %w", err)
		}
		if out != nil {
			out[n] = val
		}
		n++
		d.elemRemain--
	}

	return n, nil
}

func (d *diskSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Present(d.elemRemain)
}

func (d *diskSplit[T]) IsOrdered() bool {
	return d.ordered
}

func (d *diskSplit[T]) Close() error {
	d.closeOnce.Do(func() {
		if err := d.file.Close(); err != nil {
			d.closeErr = fmt.Errorf("close split file: %w", err)
		}
	})
	return d.closeErr
}
