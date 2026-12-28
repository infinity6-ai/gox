package sliceflowz_test

import . "github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitSlicePipeNewSplit(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		split := NewSplit([]int{1, 2, 3}, true)
		require.True(t, split.IsOrdered())
		total, ok := split.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, 3, total)

		buf := make([]int, 5)
		n, err := split.Read(ctx, buf, len(buf))
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{1, 2, 3}, buf[:n])
	}

	t.Run("NewSplit_creates_functional_vectorized_split", func(t *testing.T) {
		check(t, testScenario{
			name: "NewSplit vector read",
		})
	})
}

func TestUnitSlicePipeNewPipe(t *testing.T) {
	type testScenario struct {
		name            string
		itemCount       int
		batchSize       int
		expectedBatches int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i
		}

		p := NewPipe(items, s.batchSize)
		require.True(t, p.IsSplitsOrdered())
		require.True(t, p.IsSplitsStatic())
		require.True(t, p.IsElementsOrdered())

		readyAware, ok := p.(flowz.ReadinessAware)
		require.True(t, ok)
		require.Equal(t, s.expectedBatches, readyAware.IsReadyNewSplits())
		require.Equal(t, s.itemCount, readyAware.IsReadyToRead())
		require.False(t, readyAware.IsFull())

		count, exact := p.GetSplitTotal().Get()
		require.True(t, exact)
		require.Equal(t, s.expectedBatches, count)

		// Drain all splits
		var allCollected []int
		splitBuf := make([]flowz.Split[int], 2)
		for {
			n, err := p.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				itemBuf := make([]int, s.batchSize*2)
				for {
					readN, rErr := sp.Read(ctx, itemBuf, len(itemBuf))
					if readN > 0 {
						allCollected = append(allCollected, itemBuf[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				_ = sp.Close()
			}
		}

		require.Equal(t, items, allCollected)

		// Verify drained readiness
		require.Equal(t, 0, readyAware.IsReadyNewSplits())
		require.Equal(t, 0, readyAware.IsReadyToRead())

		// Verify metrics
		snap := p.GetMetrics()
		require.Equal(t, int64(s.itemCount), snap.ElementsIn)
		require.Equal(t, int64(s.itemCount), snap.ElementsOut)
	}

	t.Run("NewPipe_streams_items_in_configured_batches", func(t *testing.T) {
		check(t, testScenario{
			name:            "25 items in batches of 10 -> 3 batches",
			itemCount:       25,
			batchSize:       10,
			expectedBatches: 3,
		})
		check(t, testScenario{
			name:            "100 items in batches of 25 -> 4 batches",
			itemCount:       100,
			batchSize:       25,
			expectedBatches: 4,
		})
	})
}
