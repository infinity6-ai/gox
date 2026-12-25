package flowztkfilter_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkfilter"

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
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
			items[i] = i + 1 // 1..100
		}

		src := sliceflowz.NewPipe(items, s.batchSize)
		filtered := Filter(src, func(x int) bool {
			return x%2 == 0 // evens
		})

		// Verify readiness awareness
		readyAware, ok := filtered.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)
		require.False(t, readyAware.IsFull())

		var allFiltered []int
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
						allFiltered = append(allFiltered, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Len(t, allFiltered, s.expectedCount)
		for _, val := range allFiltered {
			require.True(t, val%2 == 0, "non-even item passed filter: %d", val)
		}
	}

	t.Run("filters_elements_preserving_matches_only", func(t *testing.T) {
		check(t, testScenario{
			name:          "100 items filtered for evens -> 50 items",
			itemCount:     100,
			batchSize:     20,
			expectedCount: 50,
		})
	})
}

func TestUnitFilterSplit(t *testing.T) {
	type testScenario struct {
		name     string
		items    []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		rawSplit := sliceflowz.NewSplit(s.items, true)
		filteredSplit := Split(rawSplit, func(x int) bool {
			return x > 2
		})
		defer func() {
			require.NoError(t, filteredSplit.Close())
		}()

		require.True(t, filteredSplit.IsOrdered())

		buf := make([]int, 2)
		var results []int
		for {
			n, err := filteredSplit.Read(ctx, buf, len(buf))
			if n > 0 {
				results = append(results, buf[:n]...)
			}
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		require.Equal(t, s.expected, results)
	}

	t.Run("filters_split_elements_directly", func(t *testing.T) {
		check(t, testScenario{
			name:     "filter items > 2",
			items:    []int{1, 2, 3, 4, 5},
			expected: []int{3, 4, 5},
		})
	})
}

func TestUnitFilterSplitPeekDiscard(t *testing.T) {
	ctx := context.Background()
	rawSplit := flowz.NewSliceSplit([]int{1, 2, 3, 4, 5, 6}, true)
	// Keeps even numbers: 2, 4, 6
	filteredSplit := Split(rawSplit, func(x int) bool { return x%2 == 0 })
	defer func() { require.NoError(t, filteredSplit.Close()) }()

	buf := make([]int, 2)
	n, err := filteredSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []int{2, 4}, buf[:n])

	discarded, dErr := filteredSplit.Read(ctx, nil, 1)
	require.NoError(t, dErr)
	require.Equal(t, 1, discarded)

	n, err = filteredSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []int{4, 6}, buf[:n])
}
