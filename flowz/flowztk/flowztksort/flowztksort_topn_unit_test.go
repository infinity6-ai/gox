package flowztksort_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztksort"

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitTopN(t *testing.T) {
	type testScenario struct {
		name     string
		input    []int
		n        int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 2)
		topTask, outPipe := TopN(srcPipe, TopNOptions[int]{
			N: s.n,
			Less: func(a, b int) bool {
				return a > b // descending order (largest first)
			},
			BatchSize: 2,
		})
		collector := flowztkcollect.New(outPipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 4,
		})
		sched.Register(topTask, collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("Scenario_Top_3_Largest", func(t *testing.T) {
		check(t, testScenario{
			name:     "select 3 largest items",
			input:    []int{5, 2, 9, 1, 7, 6, 8, 3, 4},
			n:        3,
			expected: []int{9, 8, 7},
		})
	})

	t.Run("Scenario_N_Larger_Than_Total", func(t *testing.T) {
		check(t, testScenario{
			name:     "n larger than total elements",
			input:    []int{3, 1, 2},
			n:        10,
			expected: []int{3, 2, 1},
		})
	})
}
