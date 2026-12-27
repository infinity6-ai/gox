package task

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/observer"
)

// TaskParams provides task-level metadata and runtime context to worker hooks.
type TaskParams struct {
	// Name is the identifier of the task.
	Name string

	// Stage contains coordinates of this task in the pipeline DAG.
	Stage observer.StageInfo

	// Observer is the telemetry sink for progress and error reporting.
	Observer observer.Observer
}

// TaskConfig specifies runtime parameters and initialized state S returned by BeginTask.
type TaskConfig[S any] struct {
	// MaxConcurrency dynamically sets the worker ceiling for this stage.
	// Defaults to unconstrained if not configured.
	MaxConcurrency flowz.Concurrency

	// TotalWork optionally advertises known total units of work for telemetry.
	TotalWork optionalz.Optional[int64]

	// State holds the initialized stage runtime state S passed to subsequent hooks.
	State S
}

// TaskState encapsulates runtime task context and user state S.
type TaskState[S any] struct {
	// Params provides read-only task identifiers and observer handles.
	Params TaskParams

	// State holds the user-defined state S initialized in BeginTask.
	State S

	// ActiveRoutines reports how many worker goroutines are currently executing Run.
	ActiveRoutines int
}

// Options configures the functional structless Task.
type Options[S any] struct {
	// Name specifies an optional human-readable task identifier.
	// Defaults to "func_task" if omitted.
	Name string

	// Stage specifies optional topological DAG coordinates.
	Stage observer.StageInfo

	// Observer specifies an optional telemetry observer for logging and metrics.
	Observer observer.Observer

	// BeginTask executes once on startup (during task.RunBegin).
	// It dynamically configures concurrency and initializes state S.
	// If omitted, S defaults to its zero value and concurrency is unconstrained.
	BeginTask func(ctx context.Context, params TaskParams) (TaskConfig[S], error)

	// Demand advertises worker demand to the scheduler on each scheduling tick.
	// If omitted, defaults to: max(0, targetConcurrency - activeRoutines) while active.
	Demand func(ctx context.Context, state TaskState[S]) int

	// Run executes one bounded quantum of compute on a dispatched worker goroutine.
	// Returning io.EOF signals that work is complete and the task enters finalization.
	// This function is required.
	Run func(ctx context.Context, state TaskState[S]) error

	// CloseTask executes once after all workers have finished (during task.RunFinalize).
	// Used for teardown (closing files, flushing buffers, committing transactions).
	CloseTask func(ctx context.Context, state TaskState[S]) error
}
