package flowztkkey_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitKey(t *testing.T) {
	type testScenario struct {
		name     string
		input    []KV[string, int]
		expected map[string]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 2)
		reduceTask, outPipe := ReduceByKeyInMemory(srcPipe, ReduceInMemoryOptions{
			BatchSize:      2,
			MaxConcurrency: 2,
		}, func(a, b int) int {
			return a + b
		})
		collector := flowztkcollect.New(outPipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 4,
		})
		sched.Register(reduceTask, collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		results := collector.Items()
		resMap := make(map[string]int)
		for _, kv := range results {
			resMap[kv.Key] = kv.Value
		}

		require.Equal(t, s.expected, resMap)
	}

	t.Run("Scenario_KeyBy", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]string{"cat", "elephant"}, 1)
		keyed := KeyBy(src, func(s string) int { return len(s) })
		collector := flowztkcollect.New(keyed)

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)
		err := sched.Run(ctx)
		require.NoError(t, err)

		items := collector.Items()
		require.Len(t, items, 2)
		require.Equal(t, 3, items[0].Key)
		require.Equal(t, "cat", items[0].Value)
		require.Equal(t, 8, items[1].Key)
		require.Equal(t, "elephant", items[1].Value)
	})

	t.Run("Scenario_ReduceByKeyInMemory_Sum", func(t *testing.T) {
		check(t, testScenario{
			name: "summing values by key across splits",
			input: []KV[string, int]{
				{Key: "a", Value: 1},
				{Key: "b", Value: 2},
				{Key: "a", Value: 10},
				{Key: "b", Value: 20},
				{Key: "c", Value: 100},
			},
			expected: map[string]int{
				"a": 11,
				"b": 22,
				"c": 100,
			},
		})
	})
}
