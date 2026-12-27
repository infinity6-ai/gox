package flowztksort_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztksort"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitKWayMerge(t *testing.T) {
	type testScenario struct {
		name     string
		branches [][]int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		pipes := make([]flowz.Pipe[int], len(s.branches))
		for i, b := range s.branches {
			pipes[i] = sliceflowz.NewPipe(b, len(b))
		}

		merged := KWayMerge(pipes, KWayMergeOptions[int]{
			Less: func(a, b int) bool {
				return a < b
			},
			BatchSize: 4,
		})

		collector := flowztkcollect.New(merged)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("Scenario_Three_Branches_Interleaved", func(t *testing.T) {
		check(t, testScenario{
			name: "three pre-sorted branches interleaved",
			branches: [][]int{
				{1, 5, 9, 13},
				{2, 6, 10, 14},
				{3, 4, 7, 8, 11, 12},
			},
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14},
		})
	})

	t.Run("Scenario_Unequal_Branch_Lengths", func(t *testing.T) {
		check(t, testScenario{
			name: "unequal branch lengths with early EOF",
			branches: [][]int{
				{10, 20},
				{1, 2, 3, 4, 5},
				{100},
			},
			expected: []int{1, 2, 3, 4, 5, 10, 20, 100},
		})
	})
}

func TestUnitKWayMergeSingleBranch(t *testing.T) {
	type testScenario struct {
		name     string
		input    []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		p := sliceflowz.NewPipe(s.input, 2)
		merged := KWayMerge([]flowz.Pipe[int]{p}, KWayMergeOptions[int]{
			Less: func(a, b int) bool { return a < b },
		})
		require.Equal(t, p, merged)
	}

	t.Run("Scenario_Single_Branch_Pass_Through", func(t *testing.T) {
		check(t, testScenario{
			name:     "single branch returns original pipe",
			input:    []int{1, 2, 3},
			expected: []int{1, 2, 3},
		})
	})
}
