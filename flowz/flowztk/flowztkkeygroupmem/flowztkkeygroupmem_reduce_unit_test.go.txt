package flowztkkeygroupmem_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeygroupmem"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitReduce(t *testing.T) {
	type testScenario struct {
		name     string
		input    []flowztkkey.KV[string, int]
		expected map[string]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 2)
		reduceTask, outPipe := flowztkkeygroupmem.Reduce(srcPipe, flowztkkeygroupmem.Options{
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

	t.Run("Scenario_SumValuesAcrossSplits", func(t *testing.T) {
		check(t, testScenario{
			name: "summing values by key across splits",
			input: []flowztkkey.KV[string, int]{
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

	t.Run("Scenario_EmptyInput", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty input yields empty map",
			input:    []flowztkkey.KV[string, int]{},
			expected: map[string]int{},
		})
	})
}
