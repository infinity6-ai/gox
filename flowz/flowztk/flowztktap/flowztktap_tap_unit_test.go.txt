package flowztktap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztktap"

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitTapTransform(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
		batchSize int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i + 1
		}

		var observedSum atomic.Int64
		src := sliceflowz.NewPipe(items, s.batchSize)
		tapped := Tap(src, func(x int) {
			observedSum.Add(int64(x))
		})

		readyAware, ok := tapped.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)

		var gathered []int
		splitBuf := make([]flowz.Split[int], 2)

		for {
			n, err := tapped.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]int, s.batchSize*2)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						gathered = append(gathered, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, items, gathered)

		var expectedSum int64
		for _, x := range items {
			expectedSum += int64(x)
		}
		require.Equal(t, expectedSum, observedSum.Load())
	}

	t.Run("taps_elements_without_modifying_stream", func(t *testing.T) {
		check(t, testScenario{
			name:      "tap 50 items",
			itemCount: 50,
			batchSize: 10,
		})
	})
}

func TestUnitTapSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var sum atomic.Int64
		src := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5}, 2)
		tapped := Tap(src, func(x int) {
			sum.Add(int64(x))
		})

		collector := flowztkcollect.New(tapped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, []int{1, 2, 3, 4, 5}, collector.Items())
		require.Equal(t, int64(15), sum.Load())
	}

	t.Run("taps_in_scheduler_pipeline", func(t *testing.T) {
		check(t, testScenario{name: "taps_in_scheduler_pipeline"})
	})
}
