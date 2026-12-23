package flowz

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
		total, ok := split.Len()
		require.True(t, ok)
		require.Equal(t, 5, total)

		// Read first batch of 2
		buf := make([]int, 2)
		n, err := split.Read(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{10, 20}, buf[:n])

		// Read second batch of 3
		buf3 := make([]int, 3)
		n, err = split.Read(ctx, buf3)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{30, 40, 50}, buf3[:n])

		// Next read returns EOF
		n, err = split.Read(ctx, buf)
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)

		// Close releases slice
		require.NoError(t, split.Close())
		rem, ok := split.Len()
		require.True(t, ok)
		require.Equal(t, 0, rem)
	}

	t.Run("vectorized_element_iteration_and_drain", func(t *testing.T) {
		check(t, testScenario{
			name: "SliceSplit read and drain",
		})
	})
}
