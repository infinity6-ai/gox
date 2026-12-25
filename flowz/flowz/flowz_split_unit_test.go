package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitSliceSplit(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []int{10, 20, 30, 40, 50}
		split := NewSliceSplit(items, true)

		require.True(t, split.IsOrdered())
		total, ok := split.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, 5, total)

		// Read first batch of 2
		buf := make([]int, 2)
		n, err := split.Read(ctx, buf, len(buf))
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{10, 20}, buf[:n])

		// Read second batch of 3
		buf3 := make([]int, 3)
		n, err = split.Read(ctx, buf3, len(buf3))
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{30, 40, 50}, buf3[:n])

		// Next read returns EOF
		n, err = split.Read(ctx, buf, len(buf))
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)

		// Close releases slice
		require.NoError(t, split.Close())
		rem, ok := split.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, 0, rem)
	}

	t.Run("vectorized_element_iteration_and_drain", func(t *testing.T) {
		check(t, testScenario{
			name: "SliceSplit read and drain",
		})
	})
}

func TestUnitSliceSplitPeekDiscard(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []int{10, 20, 30, 40, 50}
		split := NewSliceSplit(items, true)

		// Peek first 3 items multiple times: cursor must NOT advance
		buf := make([]int, 3)
		n, err := split.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{10, 20, 30}, buf[:n])

		n2, err2 := split.Peek(ctx, buf)
		require.NoError(t, err2)
		require.Equal(t, 3, n2)
		require.Equal(t, []int{10, 20, 30}, buf[:n2])

		// Partial discard of 2 items via Read with nil out
		discarded, dErr := split.Read(ctx, nil, 2)
		require.NoError(t, dErr)
		require.Equal(t, 2, discarded)

		// Next Peek sees items starting at index 2 (value 30)
		n, err = split.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{30, 40, 50}, buf[:n])

		// Discard remaining 3 items via Read with nil out
		discarded, dErr = split.Read(ctx, nil, 3)
		require.NoError(t, dErr)
		require.Equal(t, 3, discarded)

		// Further Peek returns io.EOF
		n, err = split.Peek(ctx, buf)
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)

		// Discard at EOF returns 0, io.EOF
		discarded, dErr = split.Read(ctx, nil, 1)
		require.Equal(t, 0, discarded)
		require.ErrorIs(t, dErr, io.EOF)
	}

	t.Run("peek_and_discard_two_phase_iteration", func(t *testing.T) {
		check(t, testScenario{
			name: "SliceSplit Peek and Discard",
		})
	})
}

func TestUnitSliceSplitReadMaxExceedsLenPanic(t *testing.T) {
	ctx := context.Background()
	items := []int{1, 2, 3}
	split := NewSliceSplit(items, true)
	buf := make([]int, 2)

	require.PanicsWithValue(t, "flowz: slice split read max exceeds out length", func() {
		_, _ = split.Read(ctx, buf, 5)
	})
}
