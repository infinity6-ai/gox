package flowztktap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztktap"

import (
	"context"
	"io"
	"sync/atomic"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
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

func TestUnitTapSplit(t *testing.T) {
	type testScenario struct {
		name  string
		items []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var seen []int
		rawSplit := sliceflowz.NewSplit(s.items, true)
		tappedSplit := Split(rawSplit, func(x int) {
			seen = append(seen, x)
		})
		defer func() {
			require.NoError(t, tappedSplit.Close())
		}()

		buf := make([]int, 2)
		var results []int
		for {
			n, err := tappedSplit.Read(ctx, buf, len(buf))
			if n > 0 {
				results = append(results, buf[:n]...)
			}
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		require.Equal(t, s.items, results)
		require.Equal(t, s.items, seen)
	}

	t.Run("taps_split_elements_directly", func(t *testing.T) {
		check(t, testScenario{
			name:  "tap single split",
			items: []int{10, 20, 30},
		})
	})
}

func TestUnitTapSplitPeekDiscard(t *testing.T) {
	ctx := context.Background()
	rawSplit := flowz.NewSliceSplit([]int{10, 20, 30}, true)
	var seen []int
	tapSplit := Split(rawSplit, func(x int) { seen = append(seen, x) })
	defer func() { require.NoError(t, tapSplit.Close()) }()

	buf := make([]int, 2)
	n, err := tapSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []int{10, 20}, buf[:n])
	// Peek should NOT invoke tap callback
	require.Empty(t, seen)

	// Read invokes tap callback
	n, err = tapSplit.Read(ctx, buf[:1], 1)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, []int{10}, seen)

	// Discard item 20
	discarded, dErr := tapSplit.Read(ctx, nil, 1)
	require.NoError(t, dErr)
	require.Equal(t, 1, discarded)

	// Peek next item: 30
	n, err = tapSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, []int{30}, buf[:n])
}
