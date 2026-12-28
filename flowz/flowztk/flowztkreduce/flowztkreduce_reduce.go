package flowztkreduce

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkway"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreducechunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktmp"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Task is the active coordination task that manages chunking, temporary staging,
// K-way merging, and global streaming reduction into an output pipe.
type Task[T any] struct {
	task.Base
	inPipe    flowz.Pipe[T]
	opts      Options[T]
	isEq      func(a, b T) bool
	tmpTask   *flowztktmp.Task[T]
	factory   flowztktmp.Factory[T]
	outWriter flowz.PipeWriter[T]
	outPipe   flowz.Pipe[T]

	mu     sync.Mutex
	closed bool
}

// New constructs an external reduction Task and its companion reduced output Pipe.
func New[T any](in flowz.Pipe[T], opts Options[T]) (*Task[T], flowz.Pipe[T], error) {
	if in == nil {
		return nil, nil, fmt.Errorf("flowztkreduce: input pipe must not be nil")
	}
	if opts.Less == nil {
		return nil, nil, fmt.Errorf("flowztkreduce: Less function is required")
	}
	if opts.Reduce == nil {
		return nil, nil, fmt.Errorf("flowztkreduce: Reduce function is required")
	}
	if opts.MaxMemory < 0 {
		return nil, nil, fmt.Errorf("flowztkreduce: MaxMemory cannot be negative")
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
		name = fmt.Sprintf("reduce(%s)", in.GetName())
	}

	isEq := opts.Equal
	if isEq == nil {
		isEq = func(a, b T) bool {
			return !opts.Less(a, b) && !opts.Less(b, a)
		}
	}

	// 1. Chunking and local reduction transform (splits streams into in-memory sorted and reduced runs)
	chunkPipe, err := flowztkreducechunk.New(in, flowztkreducechunk.Options[T]{
		Name:        name + "_chunk",
		Less:        opts.Less,
		Equal:       opts.Equal,
		Reduce:      opts.Reduce,
		MaxMemory:   maxMem,
		BatchSize:   batchSize,
		Concurrency: opts.MaxConcurrency.Get(1, 4),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create reducechunk pipe: %w", err)
	}

	// 2. Staging task (spills sorted and reduced runs to temp files on disk)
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
		isEq:      isEq,
		tmpTask:   tmpTask,
		factory:   tmpFact,
		outWriter: pw,
		outPipe:   pw.GetPipe(),
	}
	t.SetName(name)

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
// It sets up the K-way merge across all staged runs, wraps it in the Phase 2 streaming reduction,
// and pushes the globally reduced split to outWriter.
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

	// 4. Read the single merged split and forward wrapped reduced split to outWriter
	var spBuf [1]flowz.Split[T]
	n, rErr := kwayPipe.ReadSplits(ctx, spBuf[:])
	if rErr != nil && rErr != io.EOF {
		return fmt.Errorf("read kway split: %w", rErr)
	}

	if n > 0 {
		wrapped := newReduceSplit(spBuf[0], t.factory, t.isEq, t.opts.Reduce, t.opts.BatchSize)
		factoryRetained = true // Ownership passed to wrapped split
		if _, err := t.outWriter.SendSplits(ctx, []flowz.Split[T]{wrapped}); err != nil {
			_ = wrapped.Close()
			return fmt.Errorf("send reduced split: %w", err)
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

// StageSnapshot captures stage-level telemetry.
func (t *Task[T]) StageSnapshot() metric.StageSnapshot {
	snap := t.outPipe.GetMetrics()
	return metric.NewStageSnapshot(t.Name(), snap)
}

// reduceSplit wraps the K-way merged split and performs Phase 2 streaming reduction,
// ensuring temporary factory files are cleaned up when closed by downstream.
type reduceSplit[T any] struct {
	flowz.MemoryFetcher[T]
	inner     flowz.Split[T]
	factory   flowztktmp.Factory[T]
	isEq      func(a, b T) bool
	reduceFn  func(a, b T) T
	inBuf     []T
	inCursor  int
	inCount   int
	innerEOF  bool
	hasAcc    bool
	keyElem   T
	acc       T
	closeOnce sync.Once
}

func newReduceSplit[T any](inner flowz.Split[T], factory flowztktmp.Factory[T], isEq func(a, b T) bool, reduceFn func(a, b T) T, batchSize int) *reduceSplit[T] {
	if batchSize <= 0 {
		batchSize = 256
	}
	s := &reduceSplit[T]{
		inner:    inner,
		factory:  factory,
		isEq:     isEq,
		reduceFn: reduceFn,
		inBuf:    make([]T, batchSize),
	}
	s.FetchFn = s.fetch
	return s
}

func (s *reduceSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	written := 0
	for written < max {
		if s.inCursor >= s.inCount {
			if s.innerEOF {
				if s.hasAcc {
					if out != nil {
						out[written] = s.acc
					}
					written++
					s.hasAcc = false
				}
				if written > 0 {
					return written, nil
				}
				return 0, io.EOF
			}

			n, err := s.inner.Read(ctx, s.inBuf, len(s.inBuf))
			s.inCursor = 0
			s.inCount = n
			if err == io.EOF {
				s.innerEOF = true
			} else if err != nil {
				return written, fmt.Errorf("read inner split: %w", err)
			}
			if n == 0 {
				continue
			}
		}

		for s.inCursor < s.inCount && written < max {
			item := s.inBuf[s.inCursor]
			s.inCursor++
			if !s.hasAcc {
				s.keyElem = item
				s.acc = item
				s.hasAcc = true
				continue
			}
			if s.isEq(s.keyElem, item) {
				s.acc = s.reduceFn(s.acc, item)
			} else {
				if out != nil {
					out[written] = s.acc
				}
				written++
				s.keyElem = item
				s.acc = item
			}
		}
	}
	return written, nil
}

func (s *reduceSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *reduceSplit[T]) IsOrdered() bool {
	return true
}

func (s *reduceSplit[T]) Close() error {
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

func (s *reduceSplit[T]) ByteSize() int {
	if sz, ok := s.inner.(element.Sizer); ok {
		return sz.ByteSize()
	}
	return 1
}
