package flowztkkeyreduce_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeyreduce"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func runKeyReduceTest[K comparable, V any](
	ctx context.Context,
	t *testing.T,
	reduceTask *flowztkkeyreduce.Task[K, V],
	reducedPipe flowz.Pipe[flowztkkey.KV[K, V]],
	maxRoutines int,
) []flowztkkey.KV[K, V] {
	t.Helper()
	defer reduceTask.Close()

	collector := flowztkcollect.New(reducedPipe)

	if maxRoutines <= 0 {
		maxRoutines = 4
	}
	sched := scheduler.New(scheduler.Options{MaxRoutines: maxRoutines})
	sched.Register(reduceTask)
	sched.Register(collector)

	err := sched.Run(ctx)
	require.NoError(t, err)

	return collector.Items()
}

func TestUnitKeyReduceBasic(t *testing.T) {
	type testScenario struct {
		name     string
		input    []flowztkkey.KV[string, int]
		expected []flowztkkey.KV[string, int]
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 10)
		reduceTask, reducedPipe, err := flowztkkeyreduce.New(
			srcPipe,
			flowztkkeyreduce.Options[string, int]{
				MaxMemory: 1024 * 1024,
			},
			func(a, b int) int { return a + b },
		)
		require.NoError(t, err)

		results := runKeyReduceTest(ctx, t, reduceTask, reducedPipe, 2)
		require.Equal(t, s.expected, results)
	}

	t.Run("Scenario_WordCountInMemory", func(t *testing.T) {
		check(t, testScenario{
			name: "reduces word count in memory",
			input: []flowztkkey.KV[string, int]{
				{Key: "banana", Value: 1},
				{Key: "apple", Value: 2},
				{Key: "cherry", Value: 5},
				{Key: "banana", Value: 3},
				{Key: "apple", Value: 10},
			},
			expected: []flowztkkey.KV[string, int]{
				{Key: "apple", Value: 12},
				{Key: "banana", Value: 4},
				{Key: "cherry", Value: 5},
			},
		})
	})

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty input produces empty output",
			input:    nil,
			expected: []flowztkkey.KV[string, int]{},
		})
	})
}

func TestUnitKeyReduceDiskSpill(t *testing.T) {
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
		items := make([]flowztkkey.KV[int, int], s.itemCount)
		expectedMap := make(map[int]int)
		for i := range items {
			k := rnd.Intn(50) // 50 distinct keys
			v := rnd.Intn(10) + 1
			items[i] = flowztkkey.KV[int, int]{Key: k, Value: v}
			expectedMap[k] += v
		}

		srcPipe := sliceflowz.NewPipe(items, 32)
		reduceTask, reducedPipe, err := flowztkkeyreduce.New(
			srcPipe,
			flowztkkeyreduce.Options[int, int]{
				MaxMemory: s.maxMem, // Force disk spill
				BatchSize: 16,
			},
			func(a, b int) int { return a + b },
		)
		require.NoError(t, err)

		results := runKeyReduceTest(ctx, t, reduceTask, reducedPipe, 4)
		require.Equal(t, len(expectedMap), len(results))

		for _, kv := range results {
			expectedVal, ok := expectedMap[kv.Key]
			require.True(t, ok, "key %d must exist in expected map", kv.Key)
			require.Equal(t, expectedVal, kv.Value, "value for key %d must match", kv.Key)
			delete(expectedMap, kv.Key)
		}
		require.Empty(t, expectedMap)
	}

	t.Run("Scenario_SpillWithSmallMemory", func(t *testing.T) {
		check(t, testScenario{
			name:      "spills key-value pairs to disk across chunks",
			itemCount: 500,
			maxMem:    128,
		})
	})
}

func TestUnitKeyReduceCustomKey(t *testing.T) {
	type customID struct {
		Tenant string
		ID     int
	}

	type testScenario struct {
		name     string
		input    []flowztkkey.KV[customID, int]
		expected []flowztkkey.KV[customID, int]
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 4)
		reduceTask, reducedPipe, err := flowztkkeyreduce.New(
			srcPipe,
			flowztkkeyreduce.Options[customID, int]{
				LessKey: func(a, b customID) bool {
					if a.Tenant != b.Tenant {
						return a.Tenant < b.Tenant
					}
					return a.ID < b.ID
				},
				MaxMemory: 200,
			},
			func(a, b int) int { return a + b },
		)
		require.NoError(t, err)

		results := runKeyReduceTest(ctx, t, reduceTask, reducedPipe, 2)
		require.Equal(t, s.expected, results)
	}

	t.Run("Scenario_CustomStructKey", func(t *testing.T) {
		check(t, testScenario{
			name: "reduces with custom struct key",
			input: []flowztkkey.KV[customID, int]{
				{Key: customID{Tenant: "beta", ID: 1}, Value: 10},
				{Key: customID{Tenant: "alpha", ID: 2}, Value: 5},
				{Key: customID{Tenant: "beta", ID: 1}, Value: 20},
				{Key: customID{Tenant: "alpha", ID: 1}, Value: 100},
			},
			expected: []flowztkkey.KV[customID, int]{
				{Key: customID{Tenant: "alpha", ID: 1}, Value: 100},
				{Key: customID{Tenant: "alpha", ID: 2}, Value: 5},
				{Key: customID{Tenant: "beta", ID: 1}, Value: 30},
			},
		})
	})
}

func TestUnitKeyReduceValidation(t *testing.T) {
	type customKey struct {
		ID int
	}
	srcPipe := sliceflowz.NewPipe([]flowztkkey.KV[string, int]{{Key: "a", Value: 1}}, 10)
	customPipe := sliceflowz.NewPipe([]flowztkkey.KV[customKey, int]{{Key: customKey{ID: 1}, Value: 1}}, 10)

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		_, _, err := flowztkkeyreduce.New[string, int](nil, flowztkkeyreduce.Options[string, int]{}, func(a, b int) int { return a + b })
		require.Error(t, err)
		require.Contains(t, err.Error(), "input pipe must not be nil")
	})

	t.Run("Scenario_NilReduce", func(t *testing.T) {
		_, _, err := flowztkkeyreduce.New(srcPipe, flowztkkeyreduce.Options[string, int]{}, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "reduce function is required")
	})

	t.Run("Scenario_MissingLessKeyForNonOrderedKey", func(t *testing.T) {
		_, _, err := flowztkkeyreduce.New(customPipe, flowztkkeyreduce.Options[customKey, int]{}, func(a, b int) int { return a + b })
		require.Error(t, err)
		require.Contains(t, err.Error(), "LessKey function is required")
	})
}
