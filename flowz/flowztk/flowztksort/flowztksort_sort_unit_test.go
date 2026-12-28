package flowztksort_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksort"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func runSortTest[T any](ctx context.Context, t *testing.T, in flowz.Pipe[T], opts flowztksort.Options[T], maxRoutines int) []T {
	t.Helper()
	sortTask, sortedPipe, err := flowztksort.New(in, opts)
	require.NoError(t, err)
	defer sortTask.Close()

	collector := flowztkcollect.New(sortedPipe)

	if maxRoutines <= 0 {
		maxRoutines = 4
	}
	sched := scheduler.New(scheduler.Options{MaxRoutines: maxRoutines})
	sched.Register(sortTask)
	sched.Register(collector)

	err = sched.Run(ctx)
	require.NoError(t, err)

	return collector.Items()
}

func TestUnitSortSmallInMemory(t *testing.T) {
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
		sorted := runSortTest(ctx, t, srcPipe, flowztksort.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			MaxMemory: 1024 * 1024,
		}, 2)

		require.Equal(t, s.expected, sorted)
	}

	t.Run("Scenario_UnsortedSmall", func(t *testing.T) {
		check(t, testScenario{
			name:     "small unsorted list",
			items:    []int{42, 12, 88, 3, 19, 7},
			expected: []int{3, 7, 12, 19, 42, 88},
		})
	})

	t.Run("Scenario_AlreadySorted", func(t *testing.T) {
		check(t, testScenario{
			name:     "already sorted list",
			items:    []int{1, 2, 3, 4, 5},
			expected: []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Scenario_ReverseSorted", func(t *testing.T) {
		check(t, testScenario{
			name:     "reverse sorted list",
			items:    []int{5, 4, 3, 2, 1},
			expected: []int{1, 2, 3, 4, 5},
		})
	})
}

func TestUnitSortDiskSpill(t *testing.T) {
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
		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = rnd.Intn(100000)
		}

		srcPipe := sliceflowz.NewPipe(items, 50)
		sorted := runSortTest(ctx, t, srcPipe, flowztksort.Options[int]{
			Less:           func(a, b int) bool { return a < b },
			MaxMemory:      s.maxMem, // Force disk spill by setting small memory limit
			BatchSize:      32,
			MaxConcurrency: 4,
		}, 4)

		require.Len(t, sorted, s.itemCount)

		// Assert globally sorted
		for i := 1; i < len(sorted); i++ {
			require.True(t, sorted[i-1] <= sorted[i], "elements must be globally sorted: index %d (%d > %d)", i, sorted[i-1], sorted[i])
		}
	}

	t.Run("Scenario_DiskSpillWithManyChunks", func(t *testing.T) {
		// 1000 items * 8 bytes = 8000 bytes. With maxMem = 200 bytes, ~40 runs spilled to disk.
		check(t, testScenario{
			name:      "1000 elements spilled across multiple disk runs",
			itemCount: 1000,
			maxMem:    200,
		})
	})
}

func TestUnitSortSkewedMultiSplit(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		// 1 huge split (500 items) + 2 small splits (5 items each)
		rnd := rand.New(rand.NewSource(99))
		large := make([]int, 500)
		for i := range large {
			large[i] = rnd.Intn(50000)
		}
		small1 := []int{9999, 12, 45000, 3, 777}
		small2 := []int{8888, 1, 33333, 444, 20}

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		spLarge := flowz.NewSliceSplit(large, false)
		spSmall1 := flowz.NewSliceSplit(small1, false)
		spSmall2 := flowz.NewSliceSplit(small2, false)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{spLarge, spSmall1, spSmall2})
		require.NoError(t, err)
		pw.Close()

		sorted := runSortTest(ctx, t, pw.GetPipe(), flowztksort.Options[int]{
			Less:           func(a, b int) bool { return a < b },
			MaxMemory:      400, // force chunks
			MaxConcurrency: 4,
		}, 4)

		totalExpected := len(large) + len(small1) + len(small2)
		require.Len(t, sorted, totalExpected)

		for i := 1; i < len(sorted); i++ {
			require.True(t, sorted[i-1] <= sorted[i])
		}
	}

	t.Run("Scenario_SkewedInputsGlobalSort", func(t *testing.T) {
		check(t, testScenario{name: "skewed multi-split inputs merged into single globally sorted stream"})
	})
}

func TestUnitSortEmpty(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		srcPipe := sliceflowz.NewPipe([]int{}, 10)
		sorted := runSortTest(ctx, t, srcPipe, flowztksort.Options[int]{
			Less: func(a, b int) bool { return a < b },
		}, 2)
		require.Empty(t, sorted)
	}

	t.Run("Scenario_EmptyStream", func(t *testing.T) {
		check(t, testScenario{name: "empty input stream produces empty sorted slice"})
	})
}

func TestUnitSortInvalidOptions(t *testing.T) {
	type testScenario struct {
		name    string
		pipe    flowz.Pipe[int]
		opts    flowztksort.Options[int]
		wantErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		_, _, err := flowztksort.New(s.pipe, s.opts)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.wantErr)
	}

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		check(t, testScenario{
			name:    "nil pipe returns error",
			pipe:    nil,
			opts:    flowztksort.Options[int]{Less: func(a, b int) bool { return a < b }},
			wantErr: "input pipe must not be nil",
		})
	})

	t.Run("Scenario_NilLessFunc", func(t *testing.T) {
		srcPipe := sliceflowz.NewPipe([]int{1}, 1)
		check(t, testScenario{
			name:    "nil less returns error",
			pipe:    srcPipe,
			opts:    flowztksort.Options[int]{Less: nil},
			wantErr: "Less function is required",
		})
	})

	t.Run("Scenario_NegativeMaxMemory", func(t *testing.T) {
		srcPipe := sliceflowz.NewPipe([]int{1}, 1)
		check(t, testScenario{
			name:    "negative MaxMemory returns error",
			pipe:    srcPipe,
			opts:    flowztksort.Options[int]{Less: func(a, b int) bool { return a < b }, MaxMemory: -10},
			wantErr: "MaxMemory cannot be negative",
		})
	})
}

func TestUnitSortDAGComposition(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		items := []int{8, 3, 5, 1, 9, 2, 7, 4, 6}
		srcPipe := sliceflowz.NewPipe(items, 3)

		sortTask, sortedPipe, err := flowztksort.New(srcPipe, flowztksort.Options[int]{
			Name:      "test_sort_stage",
			Less:      func(a, b int) bool { return a < b },
			MaxMemory: 24, // ~3 items per chunk
		})
		require.NoError(t, err)
		defer sortTask.Close()

		collector := flowztkcollect.New(sortedPipe)

		sched := scheduler.New(scheduler.Options{MaxRoutines: 4})
		sched.Register(sortTask)
		sched.Register(collector)

		err = sched.Run(ctx)
		require.NoError(t, err)

		result := collector.Items()
		require.Equal(t, []int{1, 2, 3, 4, 5, 6, 7, 8, 9}, result)
	}

	t.Run("Scenario_MiniDAGWithSchedulerAndCollector", func(t *testing.T) {
		check(t, testScenario{name: "wired into scheduler with downstream collector in single Run loop"})
	})
}

type sampleRecord struct {
	ID   int
	Name string
}

func TestUnitSortStructRecords(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		records := []sampleRecord{
			{ID: 5, Name: "Charlie"},
			{ID: 2, Name: "Alice"},
			{ID: 8, Name: "Bob"},
			{ID: 1, Name: "David"},
		}

		srcPipe := sliceflowz.NewPipe(records, 2)
		sorted := runSortTest(ctx, t, srcPipe, flowztksort.Options[sampleRecord]{
			Less:           func(a, b sampleRecord) bool { return a.ID < b.ID },
			MaxMemory:      32, // force chunking and spilling
			MaxConcurrency: 2,
		}, 2)

		require.Len(t, sorted, 4)
		require.Equal(t, 1, sorted[0].ID)
		require.Equal(t, 2, sorted[1].ID)
		require.Equal(t, 5, sorted[2].ID)
		require.Equal(t, 8, sorted[3].ID)
	}

	t.Run("Scenario_StructTypeWithDefaultCodec", func(t *testing.T) {
		check(t, testScenario{name: "arbitrary struct type with GobCodec sorted correctly"})
	})
}
