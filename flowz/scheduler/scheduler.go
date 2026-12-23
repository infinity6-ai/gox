package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Options configures the central capacity scheduler.
type Options struct {
	MaxRoutines int
	Observer    observer.Observer
}

type taskRuntimeState struct {
	status    atomic.Int32
	inFlight  atomic.Int32
	completed atomic.Bool
}

func (s *taskRuntimeState) ActiveRoutines() int {
	return int(s.inFlight.Load())
}

func (s *taskRuntimeState) Status() task.Status {
	return task.Status(s.status.Load())
}

// Scheduler acts as a central capacity arbiter polling registered tasks for demand.
type Scheduler struct {
	mu    sync.Mutex
	opts  Options
	tasks []task.Task

	ctx    context.Context
	cancel context.CancelFunc

	activeRoutines atomic.Int32
	wg             sync.WaitGroup
	wakeCh         chan struct{}

	started atomic.Bool

	taskStates map[task.Task]*taskRuntimeState

	errMu sync.Mutex
	errs  []error
}

// New creates a new Scheduler with the configured options.
func New(opts Options) *Scheduler {
	if opts.MaxRoutines <= 0 {
		opts.MaxRoutines = 4
	}
	return &Scheduler{
		opts:       opts,
		taskStates: make(map[task.Task]*taskRuntimeState),
	}
}

// Register adds one or more tasks to be managed by the scheduler.
func (s *Scheduler) Register(tasks ...task.Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range tasks {
		st, exists := s.taskStates[t]
		if !exists {
			st = &taskRuntimeState{}
			st.status.Store(int32(task.StatusReady))
			s.taskStates[t] = st
			t.SetState(st)
			s.tasks = append(s.tasks, t)
		}
	}
	s.wake()
}

// Start launches the background arbitration loop. Non-blocking.
func (s *Scheduler) Start(ctx context.Context) error {
	if s.started.Swap(true) {
		return fmt.Errorf("scheduler already started")
	}

	s.ctx, s.cancel = context.WithCancel(ctx)
	s.wakeCh = make(chan struct{}, 1)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.arbitrationLoop()
	}()

	return nil
}

// Wait blocks until all tasks complete, an unhandled error occurs, or Cancel is called.
func (s *Scheduler) Wait() error {
	s.wg.Wait()

	s.errMu.Lock()
	defer s.errMu.Unlock()

	if len(s.errs) == 0 {
		if s.ctx != nil && s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return nil
	}
	return errors.Join(s.errs...)
}

// Run is a convenience method that registers, starts, and waits for completion.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.Start(ctx); err != nil {
		return fmt.Errorf("scheduler run start: %w", err)
	}
	defer s.Cancel()
	if err := s.Wait(); err != nil {
		return fmt.Errorf("scheduler run wait: %w", err)
	}
	return nil
}

// Cancel terminates all in-flight workers and marks the scheduler complete. Thread-safe.
func (s *Scheduler) Cancel() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wake()
}

type taskStateEntry struct {
	task  task.Task
	state *taskRuntimeState
}

func (s *Scheduler) taskEntries() []taskStateEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make([]taskStateEntry, len(s.tasks))
	for i, t := range s.tasks {
		entries[i] = taskStateEntry{task: t, state: s.taskStates[t]}
	}
	return entries
}

func (s *Scheduler) recordError(err error) {
	if err == nil {
		return
	}
	defer s.Cancel()
	s.errMu.Lock()
	defer s.errMu.Unlock()
	s.errs = append(s.errs, err)
}

func (s *Scheduler) wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}
