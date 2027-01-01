package task

import (
	"context"
	"fmt"
	"io"
	"runtime/debug"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mustenvelop"
	"github.com/infinity6-ai/gox/flowz/observer"
)

// New creates a functional, structless Task from the provided options.
func New[S any](opts Options[S]) Task {
	name := opts.Name
	if name == "" {
		name = opts.Stage.ID
	}
	if name == "" {
		name = "func_task"
	}

	t := &funcTask[S]{
		opts: opts,
	}
	t.SetName(name)
	return t
}

type funcTask[S any] struct {
	Base
	opts           Options[S]
	mu             sync.Mutex
	userState      S
	maxConcurrency flowz.Concurrency
	hitEOF         bool
}

func (t *funcTask[S]) taskStateLocked() TaskState[S] {
	return TaskState[S]{
		Params: TaskParams{
			Name:     t.Name(),
			Stage:    t.opts.Stage,
			Observer: t.opts.Observer,
		},
		State:          t.userState,
		ActiveRoutines: t.ActiveRoutines(),
	}
}

func (t *funcTask[S]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= StatusFinalizing {
		return 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.hitEOF {
		return 0
	}

	if t.opts.Demand != nil {
		return t.opts.Demand(ctx, t.taskStateLocked())
	}

	active := t.ActiveRoutines()
	target := t.maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *funcTask[S]) RunBegin(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.opts.BeginTask != nil {
		cfg, err := t.opts.BeginTask(ctx, TaskParams{
			Name:     t.Name(),
			Stage:    t.opts.Stage,
			Observer: t.opts.Observer,
		})
		if err != nil {
			return fmt.Errorf("func task begin: %w", err)
		}
		t.userState = cfg.State
		t.maxConcurrency = cfg.MaxConcurrency
	}

	return nil
}

func (t *funcTask[S]) checkEOFAndState() (TaskState[S], bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hitEOF {
		return TaskState[S]{}, true
	}
	return t.taskStateLocked(), false
}

func (t *funcTask[S]) markEOF() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hitEOF = true
}

func (t *funcTask[S]) taskState() TaskState[S] {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.taskStateLocked()
}

func (t *funcTask[S]) RunOne(ctx context.Context) (retErr error) {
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

			if t.opts.Observer != nil {
				t.opts.Observer.OnLog(ctx, observer.LogEntry{
					Level:   observer.LogLevelError,
					Stage:   t.opts.Stage,
					Message: fmt.Sprintf("panic in task %s: %v\n%s", t.Name(), err, stack),
					Err:     enveloped,
				})
			}

			retErr = enveloped
		}
	}()

	st, isEOF := t.checkEOFAndState()
	if isEOF {
		return io.EOF
	}

	if t.opts.Run == nil {
		t.markEOF()
		return io.EOF
	}

	err := t.opts.Run(ctx, st)
	if err == io.EOF {
		t.markEOF()
		return io.EOF
	}
	if err != nil {
		return fmt.Errorf("func task run: %w", err)
	}

	return nil
}

func (t *funcTask[S]) RunFinalize(ctx context.Context) error {
	st := t.taskState()

	if t.opts.CloseTask != nil {
		if err := t.opts.CloseTask(ctx, st); err != nil {
			return fmt.Errorf("func task close: %w", err)
		}
	}

	return nil
}
