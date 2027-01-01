// Package flowztktmp provides an active staging task that drains an input Pipe
// into temporary storage (in-memory or disk-spilled) and produces a replayable Factory.
package flowztktmp

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

var (
	_ task.Task = (*Task[any])(nil)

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

	// SkipCompress disables compression when spilling splits to temporary disk files.
	// Defaults to false (splits on disk are compressed by default).
	SkipCompress bool

	// BatchSize specifies the element chunk buffer size when reading splits. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain splits concurrently.
	// Defaults to unconstrained (deferring to scheduler capacity).
	MaxConcurrency flowz.Concurrency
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
	seq        int
	elemCount  int
	byteSize   int64
	ordered    bool
	compressed bool
	items      []T
	filePath   string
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

	if t.isFailed() {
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
	defer func() {
		_ = writer.Close()
	}()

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

func (t *Task[T]) isFailed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.failed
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
	var targetWriter io.Writer = bw
	var gw *gzip.Writer
	if !t.opts.SkipCompress {
		gz, gzErr := gzip.NewWriterLevel(bw, gzip.BestSpeed)
		if gzErr != nil {
			return fmt.Errorf("create flush gzip writer: %w", gzErr)
		}
		gw = gz
		targetWriter = gw
	}

	var scratch []byte
	var writtenBytes int64
	for _, item := range sp.items {
		enc, n, wErr := writeElement(targetWriter, t.codec, item, scratch)
		if wErr != nil {
			return fmt.Errorf("flush write element: %w", wErr)
		}
		scratch = enc
		writtenBytes += int64(n)
	}

	if gw != nil {
		if err := gw.Close(); err != nil {
			return fmt.Errorf("close flush gzip writer: %w", err)
		}
	}
	if err := bw.Flush(); err != nil {
		return fmt.Errorf("flush split writer: %w", err)
	}

	sp.filePath = filePath
	sp.items = nil
	sp.byteSize = writtenBytes
	sp.compressed = !t.opts.SkipCompress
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
	task         *Task[T]
	seq          int
	ordered      bool
	items        []T
	file         *os.File
	bufWriter    *bufio.Writer
	gzipWriter   *gzip.Writer
	targetWriter io.Writer
	elemCount    int
	byteSize     int64
	scratch      []byte
	filePath     string
	succeeded    bool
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
		enc, n, err := writeElement(w.targetWriter, w.task.codec, val, w.scratch)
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
		enc, n, err := writeElement(w.targetWriter, w.task.codec, val, w.scratch)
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
		enc, n, err := writeElement(w.targetWriter, w.task.codec, val, w.scratch)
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

	w.targetWriter = w.bufWriter
	if !w.task.opts.SkipCompress {
		gw, gzErr := gzip.NewWriterLevel(w.bufWriter, gzip.BestSpeed)
		if gzErr != nil {
			_ = f.Close()
			return fmt.Errorf("create gzip writer: %w", gzErr)
		}
		w.gzipWriter = gw
		w.targetWriter = gw
	}

	var writtenBytes int64
	for _, item := range w.items {
		enc, n, wErr := writeElement(w.targetWriter, w.task.codec, item, w.scratch)
		if wErr != nil {
			_ = w.Close()
			return fmt.Errorf("write existing item to file: %w", wErr)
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
		if w.gzipWriter != nil {
			if err := w.gzipWriter.Close(); err != nil {
				return nil, fmt.Errorf("close gzip writer: %w", err)
			}
		}
		if err := w.bufWriter.Flush(); err != nil {
			return nil, fmt.Errorf("flush split file: %w", err)
		}
		w.succeeded = true
		if err := w.Close(); err != nil {
			return nil, err
		}
		return &stagedSplit[T]{
			seq:        w.seq,
			elemCount:  w.elemCount,
			byteSize:   w.byteSize,
			ordered:    w.ordered,
			compressed: !w.task.opts.SkipCompress,
			filePath:   w.filePath,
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

func (w *workerSplitWriter[T]) Close() error {
	var firstErr error
	if w.gzipWriter != nil {
		w.gzipWriter = nil // Handled in finish, just nullify here
	}
	if w.file != nil {
		err := w.file.Close()
		w.file = nil
		if !w.succeeded && w.filePath != "" {
			_ = os.Remove(w.filePath)
		}
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("close split file: %w", err)
		}
	}
	return firstErr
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
