package flowztkfilter_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkfilter"

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitFilterTransform(t *testing.T) {
	type testScenario struct {
		name          string
		itemCount     int
		batchSize     int
		expectedCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i + 1
		}

		src := sliceflowz.NewPipe(items, s.batchSize)
		filtered := Filter(src, func(x int) bool {
			return x%2 == 0
		})

		readyAware, ok := filtered.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)
		require.False(t, readyAware.IsFull())

		var gathered []int
		splitBuf := make([]flowz.Split[int], 2)

		for {
			n, err := filtered.ReadSplits(ctx, splitBuf)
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

		require.Len(t, gathered, s.expectedCount)
		for _, x := range gathered {
			require.True(t, x%2 == 0)
		}
	}

	t.Run("filters_elements_across_splits_evenly", func(t *testing.T) {
		check(t, testScenario{
			name:          "100 items even batch size",
			itemCount:     100,
			batchSize:     20,
			expectedCount: 50,
		})
	})
}

func TestUnitFilterSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, 2)
		filtered := Filter(src, func(x int) bool {
			return x > 5
		})

		collector := flowztkcollect.New(filtered)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, []int{6, 7, 8, 9, 10}, collector.Items())

		snap := filtered.GetMetrics()
		require.Equal(t, int64(10), snap.ElementsIn)
		require.Equal(t, int64(5), snap.ElementsOut)
		require.NotNil(t, snap.TotalElements)
		require.Equal(t, int64(10), *snap.TotalElements)
		require.Len(t, snap.Pipes, 1)
	}

	t.Run("filter_integrates_with_scheduler", func(t *testing.T) {
		check(t, testScenario{name: "filter_integrates_with_scheduler"})
	})
}
