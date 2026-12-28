package flowztksort

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkway"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksortchunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktmp"
	"github.com/infinity6-ai/gox/flowz/task"
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztksort: input pipe must not be nil")

	// ErrNilLessFunc is returned when Options.Less is nil.
	ErrNilLessFunc = errors.New("flowztksort: Less function is required")

	// ErrInvalidOptions is returned when configuration options are invalid.
	ErrInvalidOptions = errors.New("flowztksort: invalid options")
)

// Options configures the external sort stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// Less reports whether element a should be ordered before element b.
	// Required.
	Less func(a, b T) bool

	// MaxMemory specifies the maximum byte budget for each sorted chunk in RAM before spilling.
	// If <= 0, defaults to 10MB (10 * 1024 * 1024).
	MaxMemory int64

	// DisableDisk prevents spilling to disk. If data exceeds MaxMemory, staging returns an error.
	DisableDisk bool

	// TempDir specifies the root directory for temporary split files (defaults to os.TempDir()).
	TempDir string

	// Codec serializes and deserializes elements when spilling to disk.
	// If nil, element.DefaultCodec[T]() is used.
	Codec element.Codec[T]

	// BatchSize specifies chunk buffer size for I/O operations. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain and sort splits concurrently.
	// Defaults to unconstrained (deferring to scheduler capacity).
	MaxConcurrency flowz.Concurrency
}

// Task is the active coordination task that manages chunking, temporary staging,
// and K-way merging into an output pipe.
type Task[T any] struct {
	task.Base
	inPipe  flowz.Pipe[T]
	opts    Options[T]
	tmpTask *flowztktmp.Task[T]
	factory flowztktmp.Factory[T]

	outWriter flowz.PipeWriter[T]
	outPipe   flowz.Pipe[T]

	mu     sync.Mutex
	closed bool
}

// New constructs an external sort Task and its companion sorted output Pipe.
func New[T any](in flowz.Pipe[T], opts Options[T]) (*Task[T], flowz.Pipe[T], error) {
	if in == nil {
		return nil, nil, ErrNilPipe
	}
	if opts.Less == nil {
		return nil, nil, ErrNilLessFunc
	}
	if opts.MaxMemory < 0 {
		return nil, nil, fmt.Errorf("%w: MaxMemory cannot be negative", ErrInvalidOptions)
	}

	maxMem := opts.MaxMemory
	if maxMem <= 0 {
		maxMem = 10 * 1024 * 1024 // 10MB default
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("sort(%s)", in.GetName())
	}

	// 1. Chunking transform (splits streams into in-memory sorted runs)
	chunkPipe, err := flowztksortchunk.New(in, flowztksortchunk.Options[T]{
		Name:        name + "_chunk",
		Less:        opts.Less,
		MaxMemory:   maxMem,
		BatchSize:   batchSize,
		Concurrency: opts.MaxConcurrency.Get(1, 4),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create sortchunk pipe: %w", err)
	}

	// 2. Staging task (spills sorted runs to temp files on disk)
	tmpTask, tmpFact, err := flowztktmp.New(chunkPipe, flowztktmp.Options[T]{
		MaxMemory:      maxMem,
		DisableDisk:    opts.DisableDisk,
		TempDir:        opts.TempDir,
		Codec:          opts.Codec,
		BatchSize:      batchSize,
		MaxConcurrency: opts.MaxConcurrency,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create tmp staging task: %w", err)
	}

	// 3. Output pipe buffer
	pw := flowz.NewPipe[T](flowz.BufferOptions{
		Name:     name + "_out",
		MinBytes: 1024,
		MaxBytes: maxMem,
	})

	t := &Task[T]{
		inPipe:    in,
		opts:      opts,
		tmpTask:   tmpTask,
		factory:   tmpFact,
		outWriter: pw,
		outPipe:   pw.GetPipe(),
	}

	return t, t.outPipe, nil
}

// RoutineDemand advertises worker demand to the scheduler based on staging progress.
func (t *Task[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing {
		return 0
	}
	return t.tmpTask.RoutineDemand(ctx)
}

// RunOne delegates execution to the underlying staging task.
func (t *Task[T]) RunOne(ctx context.Context) error {
	if t.Status() >= task.StatusFinalizing {
		return io.EOF
	}
	return t.tmpTask.RunOne(ctx)
}

// RunFinalize is called by the scheduler once all upstream data has been staged.
// It sets up the K-way merge across all staged runs and pushes the merged split to outWriter.
func (t *Task[T]) RunFinalize(ctx context.Context) (retErr error) {
	var factoryRetained bool
	defer func() {
		if retErr != nil && !factoryRetained {
			_ = t.factory.Close()
		}
	}()

	// 1. Finalize staging task
	if err := t.tmpTask.RunFinalize(ctx); err != nil {
		return fmt.Errorf("finalize staging task: %w", err)
	}

	// 2. Obtain playback pipe with static splits
	stagedPipe, err := t.factory.NewPipe()
	if err != nil {
		return fmt.Errorf("get staged pipe: %w", err)
	}

	// 3. Build K-way merge over static splits
	kwayPipe, err := flowztkkway.KWay(stagedPipe, flowztkkway.Options[T]{
		Name:      t.opts.Name + "_kway",
		Less:      t.opts.Less,
		BatchSize: t.opts.BatchSize,
	})
	if err != nil {
		return fmt.Errorf("create kway pipe: %w", err)
	}

	// 4. Read the single merged split and forward to outWriter
	var spBuf [1]flowz.Split[T]
	n, rErr := kwayPipe.ReadSplits(ctx, spBuf[:])
	if rErr != nil && rErr != io.EOF {
		return fmt.Errorf("read kway split: %w", rErr)
	}

	if n > 0 {
		wrapped := newSortSplit(spBuf[0], t.factory)
		factoryRetained = true // Ownership passed to wrapped split
		if _, err := t.outWriter.SendSplits(ctx, []flowz.Split[T]{wrapped}); err != nil {
			_ = wrapped.Close()
			return fmt.Errorf("send kway split: %w", err)
		}
	} else {
		// Empty stream: close factory now
		factoryRetained = true
		if err := t.factory.Close(); err != nil {
			return fmt.Errorf("close empty factory: %w", err)
		}
	}

	if err := t.outWriter.Close(); err != nil {
		return fmt.Errorf("close out writer: %w", err)
	}

	return nil
}

// Close releases temporary files and resources.
func (t *Task[T]) Close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	t.closed = true
	if t.factory != nil {
		return t.factory.Close()
	}
	return nil
}

// sortSplit wraps the K-way merged split to ensure temporary factory files
// are removed when the split is closed by downstream.
type sortSplit[T any] struct {
	inner     flowz.Split[T]
	factory   flowztktmp.Factory[T]
	closeOnce sync.Once
}

func newSortSplit[T any](inner flowz.Split[T], factory flowztktmp.Factory[T]) *sortSplit[T] {
	return &sortSplit[T]{
		inner:   inner,
		factory: factory,
	}
}

func (s *sortSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	return s.inner.Read(ctx, out, max)
}

func (s *sortSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	return s.inner.Peek(ctx, dst)
}

func (s *sortSplit[T]) ElementTotal() optionalz.Optional[int] {
	return s.inner.ElementTotal()
}

func (s *sortSplit[T]) IsOrdered() bool {
	return true
}

func (s *sortSplit[T]) Close() error {
	var retErr error
	s.closeOnce.Do(func() {
		err1 := s.inner.Close()
		err2 := s.factory.Close()
		if err1 != nil {
			retErr = fmt.Errorf("close inner split: %w", err1)
		} else if err2 != nil {
			retErr = fmt.Errorf("close factory: %w", err2)
		}
	})
	return retErr
}

func (s *sortSplit[T]) ByteSize() int {
	if sz, ok := s.inner.(element.Sizer); ok {
		return sz.ByteSize()
	}
	return 1
}
