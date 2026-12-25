package flowztkmap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"

import (
	"context"
	"fmt"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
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

		// Verify readiness awareness propagation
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

func TestUnitMapSplit(t *testing.T) {
	type testScenario struct {
		name  string
		items []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		rawSplit := sliceflowz.NewSplit(s.items, true)
		mappedSplit := Split(rawSplit, func(x int) int {
			return x * 10
		})
		defer func() {
			require.NoError(t, mappedSplit.Close())
		}()

		require.True(t, mappedSplit.IsOrdered())
		l, ok := mappedSplit.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, len(s.items), l)

		buf := make([]int, 4)
		var results []int
		for {
			n, err := mappedSplit.Read(ctx, buf, len(buf))
			if n > 0 {
				results = append(results, buf[:n]...)
			}
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		expected := make([]int, len(s.items))
		for i, v := range s.items {
			expected[i] = v * 10
		}
		require.Equal(t, expected, results)
	}

	t.Run("transforms_split_elements_directly", func(t *testing.T) {
		check(t, testScenario{
			name:  "mapped single split",
			items: []int{1, 2, 3, 4, 5},
		})
	})
}

func TestUnitMapSplitPeekDiscard(t *testing.T) {
	ctx := context.Background()
	rawSplit := flowz.NewSliceSplit([]int{1, 2, 3, 4, 5}, true)
	mappedSplit := Split(rawSplit, func(x int) int { return x * 10 })
	defer func() { require.NoError(t, mappedSplit.Close()) }()

	buf := make([]int, 2)
	n, err := mappedSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []int{10, 20}, buf[:n])

	discarded, dErr := mappedSplit.Read(ctx, nil, 1)
	require.NoError(t, dErr)
	require.Equal(t, 1, discarded)

	n, err = mappedSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []int{20, 30}, buf[:n])
}
