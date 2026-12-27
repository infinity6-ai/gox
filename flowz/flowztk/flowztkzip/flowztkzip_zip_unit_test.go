package flowztkzip_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkzip"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitZip2(t *testing.T) {
	type testScenario struct {
		name     string
		input1   []int
		input2   []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe(s.input1, 2)
		p2 := sliceflowz.NewPipe(s.input2, 2)

		zipped := Zip2(p1, p2, func(a, b int) int {
			return a * b
		})

		collector := flowztkcollect.New(zipped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("Scenario_Zip2_Equal_Length", func(t *testing.T) {
		check(t, testScenario{
			name:     "equal length streams",
			input1:   []int{1, 2, 3, 4},
			input2:   []int{10, 20, 30, 40},
			expected: []int{10, 40, 90, 160},
		})
	})

	t.Run("Scenario_Zip2_Unequal_Length", func(t *testing.T) {
		check(t, testScenario{
			name:     "unequal length streams",
			input1:   []int{1, 2},
			input2:   []int{10, 20, 30, 40},
			expected: []int{10, 40},
		})
	})
}

func TestUnitZip3(t *testing.T) {
	type testScenario struct {
		name     string
		input1   []int
		input2   []int
		input3   []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe(s.input1, 2)
		p2 := sliceflowz.NewPipe(s.input2, 2)
		p3 := sliceflowz.NewPipe(s.input3, 2)

		zipped := Zip3(p1, p2, p3, func(a, b, c int) int {
			return a + b + c
		})

		collector := flowztkcollect.New(zipped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("Scenario_Zip3_Sums_Triplets", func(t *testing.T) {
		check(t, testScenario{
			name:     "sums triplets",
			input1:   []int{1, 2, 3},
			input2:   []int{10, 20, 30},
			input3:   []int{100, 200, 300},
			expected: []int{111, 222, 333},
		})
	})
}

func TestUnitZipN(t *testing.T) {
	type testScenario struct {
		name     string
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe([]int{1, 2}, 1)
		p2 := sliceflowz.NewPipe([]int{3, 4}, 1)
		p3 := sliceflowz.NewPipe([]int{5, 6}, 1)
		p4 := sliceflowz.NewPipe([]int{7, 8}, 1)

		zipped := Zip([]flowz.Pipe[int]{p1, p2, p3, p4}, func(items []int) int {
			sum := 0
			for _, v := range items {
				sum += v
			}
			return sum
		})

		collector := flowztkcollect.New(zipped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("Scenario_ZipN_Four_Streams", func(t *testing.T) {
		check(t, testScenario{
			name:     "four streams",
			expected: []int{1 + 3 + 5 + 7, 2 + 4 + 6 + 8},
		})
	})
}
