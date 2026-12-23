package task

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Status represents the execution lifecycle phase of a task.
type Status int

const (
	StatusNone       Status = iota // Uninitialized or unattached to a scheduler
	StatusReady                    // Registered with scheduler, waiting to start
	StatusStarting                 // Executing RunBegin
	StatusRunning                  // Executing RunOne
	StatusFinalizing               // All RunOne workers finished, executing RunFinalize
	StatusFinalized                // RunFinalize finished, task complete
)

func (s Status) String() string {
	switch s {
	case StatusNone:
		return "NONE"
	case StatusReady:
		return "READY"
	case StatusStarting:
		return "STARTING"
	case StatusRunning:
		return "RUNNING"
	case StatusFinalizing:
		return "FINALIZING"
	case StatusFinalized:
		return "FINALIZED"
	default:
		return "UNKNOWN"
	}
}

// State gives tasks access to runtime metrics and state managed by the Scheduler.
type State interface {
	// ActiveRoutines returns the number of worker goroutines currently executing RunOne for this task.
	ActiveRoutines() int

	// Status returns the current lifecycle phase of the task.
	Status() Status
}

// Task is the complete lifecycle contract for a runnable pipeline stage.
type Task interface {
	// Name returns the identifier of the task.
	Name() string

	// SetState is invoked by the Scheduler to inject runtime task state.
	SetState(s State)

	// RoutineDemand advertises net additional worker demand given the current pipeline and context state:
	// > 0: Wants additional workers.
	// == 0: Satisfied or blocked on backpressure/readiness.
	// < 0: Excess workers.
	RoutineDemand(ctx context.Context) int

	// RunBegin is called once before any workers are dispatched to perform stage setup.
	RunBegin(ctx context.Context) error

	// RunOne executes one bounded quantum of compute: exactly one Split or ready batch.
	RunOne(ctx context.Context) error

	// RunFinalize is invoked exactly once by the Scheduler after all RunOne workers have finished.
	RunFinalize(ctx context.Context) error
}

// Base provides standard state delegation and default no-op implementations for lifecycle methods.
// Custom tasks should embed task.Base to satisfy Task.
type Base struct {
	name  string
	state State
}

// Name returns the configured name of the task, or "task" if unset.
func (b *Base) Name() string {
	if b.name != "" {
		return b.name
	}
	return "task"
}

// SetName sets the task identifier.
func (b *Base) SetName(name string) {
	b.name = name
}

// SetState injects the runtime State handle.
func (b *Base) SetState(s State) {
	b.state = s
}

// ActiveRoutines returns the current in-flight worker count from runtime State, or 0 if uninitialized.
func (b *Base) ActiveRoutines() int {
	if b.state != nil {
		return b.state.ActiveRoutines()
	}
	return 0
}

// Status returns the current lifecycle phase from runtime State, or StatusNone if uninitialized.
func (b *Base) Status() Status {
	if b.state != nil {
		return b.state.Status()
	}
	return StatusNone
}

// RunBegin is a default no-op stage initialization hook.
func (b *Base) RunBegin(ctx context.Context) error {
	return nil
}

// RunFinalize is a default no-op stage finalization hook.
func (b *Base) RunFinalize(ctx context.Context) error {
	return nil
}

// NewTask creates a new Task that consumes splits from in and executes runFn for each split.
func NewTask[T any](in flowz.Pipe[T], runFn func(ctx context.Context, split flowz.Split[T]) error) Task {
	return NewLocalTask(in, runFn, LocalTaskOptions{
		MaxConcurrency: 4,
	})
}
