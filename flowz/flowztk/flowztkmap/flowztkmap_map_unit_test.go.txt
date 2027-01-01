package flowztkmap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitMapTransform(t *testing.T) {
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

		src := sliceflowz.NewPipe(items, s.batchSize)
		mapped := Map(src, func(x int) string {
			return fmt.Sprintf("item-%d", x*2)
		})

		readyAware, ok := mapped.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)
		require.False(t, readyAware.IsFull())

		var allTransformed []string
		splitBuf := make([]flowz.Split[string], 2)

		for {
			n, err := mapped.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]string, s.batchSize*2)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						allTransformed = append(allTransformed, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Len(t, allTransformed, s.itemCount)
		for i := 0; i < s.itemCount; i++ {
			expected := fmt.Sprintf("item-%d", (i+1)*2)
			require.Equal(t, expected, allTransformed[i])
		}
	}

	t.Run("lazily_transforms_elements_across_splits", func(t *testing.T) {
		check(t, testScenario{
			name:      "50 items in batches of 10 mapped to string",
			itemCount: 50,
			batchSize: 10,
		})
	})
}

func TestUnitMapSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5}, 2)
		mapped := Map(src, func(x int) int {
			return x * 10
		})

		collector := flowztkcollect.New(mapped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, []int{10, 20, 30, 40, 50}, collector.Items())

		snap := mapped.GetMetrics()
		require.Equal(t, int64(5), snap.ElementsIn)
		require.Equal(t, int64(5), snap.ElementsOut)
		require.NotNil(t, snap.TotalElements)
		require.Equal(t, int64(5), *snap.TotalElements)
		require.Len(t, snap.Pipes, 1)
	}

	t.Run("map_integrates_with_scheduler", func(t *testing.T) {
		check(t, testScenario{name: "map_integrates_with_scheduler"})
	})
}
