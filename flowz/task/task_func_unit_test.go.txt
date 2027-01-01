package task_test

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	. "github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitFuncTaskLifecycle(t *testing.T) {
	type testScenario struct {
		name        string
		targetCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var beginCalls atomic.Int32
		var closeCalls atomic.Int32
		var processed atomic.Int32

		type state struct {
			limit int
		}

		task := New[*state](Options[*state]{
			Name: "test_func_task",
			BeginTask: func(ctx context.Context, params TaskParams) (TaskConfig[*state], error) {
				beginCalls.Add(1)
				require.Equal(t, "test_func_task", params.Name)
				return TaskConfig[*state]{
					MaxConcurrency: flowz.Concurrency(2),
					State:          &state{limit: s.targetCount},
				}, nil
			},
			Run: func(ctx context.Context, st TaskState[*state]) error {
				curr := processed.Add(1)
				if int(curr) > st.State.limit {
					return io.EOF
				}
				return nil
			},
			CloseTask: func(ctx context.Context, st TaskState[*state]) error {
				closeCalls.Add(1)
				return nil
			},
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(task)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, int32(1), beginCalls.Load())
		require.Equal(t, int32(1), closeCalls.Load())
		require.GreaterOrEqual(t, int(processed.Load()), s.targetCount)
	}

	t.Run("Scenario_Full_Lifecycle_Run", func(t *testing.T) {
		check(t, testScenario{
			name:        "runs to completion and finalizes",
			targetCount: 10,
		})
	})
}

func TestUnitFuncTaskCustomDemand(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var quota atomic.Int32
		quota.Store(3)

		task := New[any](Options[any]{
			Name: "demand_task",
			Demand: func(ctx context.Context, state TaskState[any]) int {
				rem := int(quota.Load())
				if rem <= 0 {
					return 0
				}
				return 1
			},
			Run: func(ctx context.Context, state TaskState[any]) error {
				val := quota.Add(-1)
				if val <= 0 {
					return io.EOF
				}
				return nil
			},
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(task)

		err := sched.Run(ctx)
		require.NoError(t, err)
		require.LessOrEqual(t, quota.Load(), int32(0))
	}

	t.Run("Scenario_Custom_Demand_Gating", func(t *testing.T) {
		check(t, testScenario{name: "custom demand limits worker allocation"})
	})
}

func TestUnitFuncTaskPanicBarrier(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		task := New[any](Options[any]{
			Name: "panic_task",
			Run: func(ctx context.Context, state TaskState[any]) error {
				panic(errors.New("simulated worker failure"))
			},
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
		sched.Register(task)

		err := sched.Run(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "simulated worker failure")
	}

	t.Run("Scenario_Recovers_Panics_Safely", func(t *testing.T) {
		check(t, testScenario{name: "panic barrier recovers error"})
	})
}
