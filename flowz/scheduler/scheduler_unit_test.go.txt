package scheduler_test

import . "github.com/infinity6-ai/gox/flowz/scheduler"

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

type mockTask struct {
	task.Base
	demand atomic.Int32
	runFn  func(ctx context.Context) error
}

func (m *mockTask) RunOne(ctx context.Context) error {
	if m.runFn != nil {
		return m.runFn(ctx)
	}
	return io.EOF
}

func (m *mockTask) RoutineDemand(ctx context.Context) int {
	rem := int(m.demand.Load()) - m.ActiveRoutines()
	if rem < 0 {
		return 0
	}
	return rem
}

func TestUnitSchedulerLifecycle(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		sched := New(Options{MaxRoutines: 2})

		var executed atomic.Int32
		mock := &mockTask{
			runFn: func(ctx context.Context) error {
				executed.Add(1)
				return io.EOF
			},
		}
		mock.demand.Store(1)

		sched.Register(mock)

		err := sched.Run(ctx)
		require.NoError(t, err)
		require.Equal(t, int32(1), executed.Load())
	}

	t.Run("runs_registered_task_to_completion", func(t *testing.T) {
		check(t, testScenario{
			name: "Normal lifecycle",
		})
	})
}

func TestUnitSchedulerErrorAggregation(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		sched := New(Options{MaxRoutines: 2})

		errTask1 := errors.New("task 1 failed")
		mock1 := &mockTask{
			runFn: func(ctx context.Context) error {
				return errTask1
			},
		}
		mock1.demand.Store(1)

		sched.Register(mock1)

		err := sched.Run(ctx)
		require.Error(t, err)
		require.ErrorIs(t, err, errTask1)
	}

	t.Run("aggregates_task_errors_via_errors_join", func(t *testing.T) {
		check(t, testScenario{
			name: "Task error propagation",
		})
	})
}

func TestUnitSchedulerCancellation(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		sched := New(Options{MaxRoutines: 2})

		mock := &mockTask{
			runFn: func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(1 * time.Second):
					return io.EOF
				}
			},
		}
		mock.demand.Store(1)
		sched.Register(mock)

		cancelCtx, cancel := context.WithCancel(context.Background())
		require.NoError(t, sched.Start(cancelCtx))

		// Cancel after a brief moment
		time.Sleep(20 * time.Millisecond)
		cancel()

		err := sched.Wait()
		require.ErrorIs(t, err, context.Canceled)
	}

	t.Run("cancels_cleanly_on_context_cancellation", func(t *testing.T) {
		check(t, testScenario{
			name: "Context cancellation unblocking",
		})
	})
}

type mockNamedTask struct {
	mockTask
	name string
}

func (m *mockNamedTask) Name() string {
	return m.name
}

func TestUnitSchedulerPanicRecovery(t *testing.T) {
	type testScenario struct {
		name           string
		panicVal       any
		expectedStage  string
		expectedSubstr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		sched := New(Options{MaxRoutines: 2})

		mock := &mockNamedTask{
			name: s.expectedStage,
		}
		mock.runFn = func(ctx context.Context) error {
			panic(s.panicVal)
		}
		mock.demand.Store(1)
		sched.Register(mock)

		err := sched.Run(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.expectedStage+" panic: "+s.expectedSubstr)
	}

	t.Run("Scenario_Error_Panic", func(t *testing.T) {
		check(t, testScenario{
			name:           "error panic",
			panicVal:       errors.New("nil pointer dereference"),
			expectedStage:  "custom_worker",
			expectedSubstr: "nil pointer dereference",
		})
	})

	t.Run("Scenario_String_Panic", func(t *testing.T) {
		check(t, testScenario{
			name:           "string panic",
			panicVal:       "unexpected invariant failure",
			expectedStage:  "scanner_stage",
			expectedSubstr: "unexpected invariant failure",
		})
	})
}

func TestUnitSchedulerUncompletedTaskStall(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		sched := New(Options{MaxRoutines: 2})

		var task1Run atomic.Int32
		task1 := &mockTask{
			runFn: func(ctx context.Context) error {
				task1Run.Add(1)
				return io.EOF
			},
		}
		task1.demand.Store(1)

		var task2Run atomic.Int32
		task2 := &mockTask{
			runFn: func(ctx context.Context) error {
				task2Run.Add(1)
				return io.EOF
			},
		}
		// Task 2 has demand 0 (e.g. waiting for splits from an empty upstream)
		task2.demand.Store(0)

		sched.Register(task1)
		sched.Register(task2)

		err := sched.Run(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "deadlock detected")
	}

	t.Run("Scenario_Downstream_Zero_Demand_Deadlock_Detected", func(t *testing.T) {
		check(t, testScenario{
			name: "downstream task with zero demand triggers deadlock detection",
		})
	})
}

type mockFinalizerTask struct {
	mockTask
	finalized atomic.Bool
}

func (m *mockFinalizerTask) RunFinalize(ctx context.Context) error {
	m.finalized.Store(true)
	return nil
}

func TestUnitSchedulerFinalizer(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		sched := New(Options{MaxRoutines: 2})

		task := &mockFinalizerTask{}
		task.demand.Store(1)
		sched.Register(task)

		err := sched.Run(ctx)
		require.NoError(t, err)
		require.True(t, task.finalized.Load(), "scheduler should have invoked Finalize")
	}

	t.Run("Scenario_Finalizer_Called_On_Completion", func(t *testing.T) {
		check(t, testScenario{
			name: "scheduler calls Finalize on completed task",
		})
	})
}

type demandAwareTask struct {
	task.Base
	runFn    func(ctx context.Context) error
	demandFn func() int
}

func (d *demandAwareTask) RunOne(ctx context.Context) error {
	if d.runFn != nil {
		return d.runFn(ctx)
	}
	return io.EOF
}

func (d *demandAwareTask) RoutineDemand(ctx context.Context) int {
	if d.demandFn != nil {
		return d.demandFn() - d.ActiveRoutines()
	}
	return 0
}

func TestUnitSchedulerConsumerFirstPriority(t *testing.T) {
	type testScenario struct {
		name        string
		maxRoutines int
		itemCount   int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		sched := New(Options{MaxRoutines: s.maxRoutines})

		ch1 := make(chan int, 1)

		var produced, consumed atomic.Int32
		var prodDone atomic.Bool

		producer := &demandAwareTask{
			runFn: func(ctx context.Context) error {
				val := int(produced.Add(1))
				if val > s.itemCount {
					prodDone.Store(true)
					close(ch1)
					return io.EOF
				}
				ch1 <- val
				return nil
			},
			demandFn: func() int {
				if prodDone.Load() {
					return 0
				}
				return 1
			},
		}

		consumer := &demandAwareTask{
			runFn: func(ctx context.Context) error {
				val, ok := <-ch1
				if !ok {
					return io.EOF
				}
				consumed.Add(1)
				_ = val
				return nil
			},
			demandFn: func() int {
				// Readiness-aware: consumer only demands a worker when items are buffered or upstream is closed
				if len(ch1) > 0 || prodDone.Load() {
					return 1
				}
				return 0
			},
		}

		// Register in producer-first order; scheduler consumer-first priority guarantees consumer runs first when buffer has items
		sched.Register(producer, consumer)

		err := sched.Run(ctx)
		require.NoError(t, err)
		require.Equal(t, int32(s.itemCount), consumed.Load())
	}

	t.Run("Scenario_Single_Worker_Pool", func(t *testing.T) {
		check(t, testScenario{
			name:        "single worker pool alternates consumer-first without deadlock",
			maxRoutines: 1,
			itemCount:   50,
		})
	})

	t.Run("Scenario_Constrained_Two_Worker_Pool", func(t *testing.T) {
		check(t, testScenario{
			name:        "two worker pool drains bounded channels without starvation",
			maxRoutines: 2,
			itemCount:   100,
		})
	})
}
