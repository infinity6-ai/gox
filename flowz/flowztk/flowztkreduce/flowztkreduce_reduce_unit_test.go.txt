package flowztkreduce_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreduce"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func runReduceTest[T any](ctx context.Context, t *testing.T, in flowz.Pipe[T], opts flowztkreduce.Options[T], maxRoutines int) []T {
	t.Helper()
	reduceTask, reducedPipe, err := flowztkreduce.New(in, opts)
	require.NoError(t, err)
	defer reduceTask.Close()

	collector := flowztkcollect.New(reducedPipe)

	if maxRoutines <= 0 {
		maxRoutines = 4
	}
	sched := scheduler.New(scheduler.Options{MaxRoutines: maxRoutines})
	sched.Register(reduceTask)
	sched.Register(collector)

	err = sched.Run(ctx)
	require.NoError(t, err)

	return collector.Items()
}

func TestUnitReduceSmallInMemory(t *testing.T) {
	type testScenario struct {
		name     string
		items    []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.items, 10)
		reduced := runReduceTest(ctx, t, srcPipe, flowztkreduce.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			Reduce:    func(a, b int) int { return a + b },
			MaxMemory: 1024 * 1024,
		}, 2)

		require.Equal(t, s.expected, reduced)
	}

	t.Run("Scenario_UnsortedWithDuplicates", func(t *testing.T) {
		check(t, testScenario{
			name:     "small unsorted list with duplicates",
			items:    []int{42, 12, 42, 3, 12, 7},
			expected: []int{3, 7, 24, 84}, // 3, 7, 12+12=24, 42+42=84
		})
	})

	t.Run("Scenario_AlreadyUniqueSorted", func(t *testing.T) {
		check(t, testScenario{
			name:     "already sorted unique list",
			items:    []int{1, 2, 3, 4, 5},
			expected: []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Scenario_AllIdentical", func(t *testing.T) {
		check(t, testScenario{
			name:     "all elements identical",
			items:    []int{5, 5, 5, 5, 5},
			expected: []int{25},
		})
	})

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty list",
			items:    nil,
			expected: []int{},
		})
	})
}

func TestUnitReduceDiskSpill(t *testing.T) {
	type entry struct {
		Key int
		Val int
	}

	type testScenario struct {
		name      string
		itemCount int
		maxMem    int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		rnd := rand.New(rand.NewSource(42))
		items := make([]entry, s.itemCount)
		expectedMap := make(map[int]int)
		for i := range items {
			k := rnd.Intn(100) // 100 distinct keys
			v := rnd.Intn(10) + 1
			items[i] = entry{Key: k, Val: v}
			expectedMap[k] += v
		}

		srcPipe := sliceflowz.NewPipe(items, 64)
		reduced := runReduceTest(ctx, t, srcPipe, flowztkreduce.Options[entry]{
			Less:  func(a, b entry) bool { return a.Key < b.Key },
			Equal: func(a, b entry) bool { return a.Key == b.Key },
			Reduce: func(a, b entry) entry {
				return entry{Key: a.Key, Val: a.Val + b.Val}
			},
			MaxMemory: s.maxMem, // Force disk spill
			BatchSize: 32,
		}, 4)

		require.Equal(t, len(expectedMap), len(reduced))
		for _, item := range reduced {
			expectedVal, ok := expectedMap[item.Key]
			require.True(t, ok, "key %d must exist in expected map", item.Key)
			require.Equal(t, expectedVal, item.Val, "value for key %d must match", item.Key)
			delete(expectedMap, item.Key)
		}
		require.Empty(t, expectedMap)
	}

	t.Run("Scenario_Spill1000ItemsSmallRAM", func(t *testing.T) {
		check(t, testScenario{
			name:      "spill 1000 items with 120 bytes max memory (~15 ints per chunk)",
			itemCount: 1000,
			maxMem:    120,
		})
	})
}

func TestUnitReduceCustomStruct(t *testing.T) {
	type wordCount struct {
		Word  string
		Count int
	}

	type testScenario struct {
		name     string
		input    []wordCount
		expected []wordCount
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 4)
		reduced := runReduceTest(ctx, t, srcPipe, flowztkreduce.Options[wordCount]{
			Less:  func(a, b wordCount) bool { return a.Word < b.Word },
			Equal: func(a, b wordCount) bool { return a.Word == b.Word },
			Reduce: func(a, b wordCount) wordCount {
				return wordCount{Word: a.Word, Count: a.Count + b.Count}
			},
			MaxMemory: 200, // Small memory to test cross-chunk reduction
			BatchSize: 2,
		}, 2)

		require.Equal(t, s.expected, reduced)
	}

	t.Run("Scenario_WordCountCrossChunks", func(t *testing.T) {
		check(t, testScenario{
			name: "word counts reduced across multiple chunks",
			input: []wordCount{
				{Word: "banana", Count: 1},
				{Word: "apple", Count: 2},
				{Word: "cherry", Count: 5},
				{Word: "banana", Count: 3},
				{Word: "apple", Count: 10},
				{Word: "cherry", Count: 1},
			},
			expected: []wordCount{
				{Word: "apple", Count: 12},
				{Word: "banana", Count: 4},
				{Word: "cherry", Count: 6},
			},
		})
	})
}

func TestUnitReduceValidation(t *testing.T) {
	srcPipe := sliceflowz.NewPipe([]int{1, 2, 3}, 10)

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		_, _, err := flowztkreduce.New[int](nil, flowztkreduce.Options[int]{
			Less:   func(a, b int) bool { return a < b },
			Reduce: func(a, b int) int { return a + b },
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "input pipe must not be nil")
	})

	t.Run("Scenario_NilLess", func(t *testing.T) {
		_, _, err := flowztkreduce.New(srcPipe, flowztkreduce.Options[int]{
			Less:   nil,
			Reduce: func(a, b int) int { return a + b },
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Less function is required")
	})

	t.Run("Scenario_NilReduce", func(t *testing.T) {
		_, _, err := flowztkreduce.New(srcPipe, flowztkreduce.Options[int]{
			Less:   func(a, b int) bool { return a < b },
			Reduce: nil,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Reduce function is required")
	})

	t.Run("Scenario_NegativeMaxMemory", func(t *testing.T) {
		_, _, err := flowztkreduce.New(srcPipe, flowztkreduce.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			Reduce:    func(a, b int) int { return a + b },
			MaxMemory: -1,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "MaxMemory cannot be negative")
	})
}
