package scheduler_test

import . "github.com/infinity6-ai/gox/flowz/scheduler"

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitSchedulerLoopConcurrencyCap(t *testing.T) {
	type testScenario struct {
		name        string
		maxRoutines int
		totalJobs   int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		sched := New(Options{MaxRoutines: s.maxRoutines})

		var currentActive atomic.Int32
		var peakActive atomic.Int32
		var completedJobs atomic.Int32

		var taskMock *mockTask
		taskMock = &mockTask{
			runFn: func(ctx context.Context) error {
				curr := currentActive.Add(1)
				for {
					peak := peakActive.Load()
					if curr <= peak {
						break
					}
					if peakActive.CompareAndSwap(peak, curr) {
						break
					}
				}

				time.Sleep(5 * time.Millisecond)

				currentActive.Add(-1)
				completed := completedJobs.Add(1)
				taskMock.demand.Add(-1)
				if int(completed) >= s.totalJobs {
					return io.EOF
				}
				return nil
			},
		}
		taskMock.demand.Store(int32(s.totalJobs))
		sched.Register(taskMock)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.True(t, peakActive.Load() <= int32(s.maxRoutines), "peak active %d exceeded max %d", peakActive.Load(), s.maxRoutines)
		require.True(t, peakActive.Load() > 0)
	}

	t.Run("concurrency_strictly_capped_at_max_routines", func(t *testing.T) {
		check(t, testScenario{
			name:        "MaxRoutines = 4 with 20 jobs",
			maxRoutines: 4,
			totalJobs:   20,
		})
	})

	t.Run("single_thread_cooperative_concurrency_is_exactly_1", func(t *testing.T) {
		check(t, testScenario{
			name:        "MaxRoutines = 1 with 10 jobs",
			maxRoutines: 1,
			totalJobs:   10,
		})
	})
}
