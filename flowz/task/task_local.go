package task

import (
	"context"
	"fmt"
	"io"
	"runtime/debug"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mustenvelop"
	"github.com/infinity6-ai/gox/flowz/observer"
)

// LocalTaskOptions configures a local task execution stage.
type LocalTaskOptions struct {
	Name           string
	MaxConcurrency flowz.Concurrency
	Observer       observer.Observer
	Stage          observer.StageInfo
}

// LocalTask wraps an arbitrary user-defined split processing closure into a Task.
type LocalTask[T any] struct {
	Base
	inPipe         flowz.Pipe[T]
	runFn          func(ctx context.Context, split flowz.Split[T]) error
	maxConcurrency flowz.Concurrency
	observer       observer.Observer
	stage          observer.StageInfo
}

// NewLocalTask creates a new LocalTask with configured concurrency and observability options.
func NewLocalTask[T any](in flowz.Pipe[T], runFn func(ctx context.Context, split flowz.Split[T]) error, opts LocalTaskOptions) *LocalTask[T] {
	name := opts.Name
	if name == "" {
		name = opts.Stage.ID
	}
	if name == "" {
		name = "local_task"
	}
	t := &LocalTask[T]{
		inPipe:         in,
		runFn:          runFn,
		maxConcurrency: opts.MaxConcurrency,
		observer:       opts.Observer,
		stage:          opts.Stage,
	}
	t.SetName(name)
	return t
}

// RoutineDemand advertises net worker demand to the scheduler.
func (t *LocalTask[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.inPipe == nil {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF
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

	target := t.maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// RunOne claims exactly one Split from inPipe and executes runFn wrapped in an automatic panic barrier.
func (t *LocalTask[T]) RunOne(ctx context.Context) (retErr error) {
	// Automatic panic barrier
	defer func() {
		if r := recover(); r != nil {
			var err error
			if e, ok := r.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("task panic: %v", r)
			}

			stack := string(debug.Stack())
			enveloped := mustenvelop.Envelop(ctx, err)

			if t.observer != nil {
				t.observer.OnLog(ctx, observer.LogEntry{
					Level:   observer.LogLevelError,
					Stage:   t.stage,
					Message: fmt.Sprintf("panic in stage %s: %v\n%s", t.stage.ID, err, stack),
					Err:     enveloped,
				})
			}

			retErr = enveloped
		}
	}()

	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[T]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("localtask read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	span := observer.GetSpan(ctx)
	if span == nil && t.stage.ID != "" {
		span = observer.NewSpan(t.stage.ID, "", observer.SpanTypeStage, t.stage)
		ctx = observer.WithSpan(ctx, span)
	}

	if t.observer != nil && span != nil {
		t.observer.OnSpanBegin(ctx, span)
		defer t.observer.OnSpanEnd(ctx, span)
	}

	if runErr := t.runFn(ctx, split); runErr != nil {
		return fmt.Errorf("localtask runFn: %w", runErr)
	}

	return err
}
