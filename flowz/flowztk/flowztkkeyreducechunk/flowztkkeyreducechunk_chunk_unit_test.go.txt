package flowztkkeyreducechunk_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeyreducechunk"
	"github.com/stretchr/testify/require"
)

func TestUnitKeyReduceChunk(t *testing.T) {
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
		chunkPipe, err := flowztkkeyreducechunk.New(
			srcPipe,
			flowztkkeyreducechunk.Options[string, int]{
				MaxMemory: 1024 * 1024,
			},
			func(a, b int) int { return a + b },
		)
		require.NoError(t, err)

		var splitBuf [1]flowz.Split[flowztkkey.KV[string, int]]
		n, err := chunkPipe.ReadSplits(ctx, splitBuf[:])
		if len(s.input) == 0 {
			require.Equal(t, io.EOF, err)
			return
		}
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		defer sp.Close()

		var got []flowztkkey.KV[string, int]
		buf := make([]flowztkkey.KV[string, int], 10)
		for {
			rn, rErr := sp.Read(ctx, buf, len(buf))
			if rn > 0 {
				got = append(got, buf[:rn]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}

		require.Equal(t, s.expected, got)
	}

	t.Run("Scenario_WordCountChunk", func(t *testing.T) {
		check(t, testScenario{
			name: "reduces word count in single chunk with natural ordering",
			input: []flowztkkey.KV[string, int]{
				{Key: "banana", Value: 1},
				{Key: "apple", Value: 2},
				{Key: "banana", Value: 3},
				{Key: "apple", Value: 4},
			},
			expected: []flowztkkey.KV[string, int]{
				{Key: "apple", Value: 6},
				{Key: "banana", Value: 4},
			},
		})
	})

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty input produces EOF",
			input:    nil,
			expected: nil,
		})
	})
}

func TestUnitKeyReduceChunkCustomKey(t *testing.T) {
	type complexKey struct {
		Category string
		Sub      string
	}

	type testScenario struct {
		name     string
		input    []flowztkkey.KV[complexKey, int]
		expected []flowztkkey.KV[complexKey, int]
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 10)
		chunkPipe, err := flowztkkeyreducechunk.New(
			srcPipe,
			flowztkkeyreducechunk.Options[complexKey, int]{
				LessKey: func(a, b complexKey) bool {
					if a.Category != b.Category {
						return a.Category < b.Category
					}
					return a.Sub < b.Sub
				},
				MaxMemory: 1024 * 1024,
			},
			func(a, b int) int { return a + b },
		)
		require.NoError(t, err)

		var splitBuf [1]flowz.Split[flowztkkey.KV[complexKey, int]]
		n, err := chunkPipe.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		defer sp.Close()

		var got []flowztkkey.KV[complexKey, int]
		buf := make([]flowztkkey.KV[complexKey, int], 10)
		for {
			rn, rErr := sp.Read(ctx, buf, len(buf))
			if rn > 0 {
				got = append(got, buf[:rn]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}

		require.Equal(t, s.expected, got)
	}

	t.Run("Scenario_CustomKeyReduction", func(t *testing.T) {
		check(t, testScenario{
			name: "reduces items with non-ordered struct keys",
			input: []flowztkkey.KV[complexKey, int]{
				{Key: complexKey{Category: "fruit", Sub: "apple"}, Value: 10},
				{Key: complexKey{Category: "vegetable", Sub: "carrot"}, Value: 5},
				{Key: complexKey{Category: "fruit", Sub: "apple"}, Value: 15},
			},
			expected: []flowztkkey.KV[complexKey, int]{
				{Key: complexKey{Category: "fruit", Sub: "apple"}, Value: 25},
				{Key: complexKey{Category: "vegetable", Sub: "carrot"}, Value: 5},
			},
		})
	})
}

func TestUnitKeyReduceChunkValidation(t *testing.T) {
	type customKey struct {
		ID int
	}
	srcPipe := sliceflowz.NewPipe([]flowztkkey.KV[string, int]{{Key: "a", Value: 1}}, 10)
	customPipe := sliceflowz.NewPipe([]flowztkkey.KV[customKey, int]{{Key: customKey{ID: 1}, Value: 1}}, 10)

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		_, err := flowztkkeyreducechunk.New[string, int](nil, flowztkkeyreducechunk.Options[string, int]{}, func(a, b int) int { return a + b })
		require.Error(t, err)
		require.Contains(t, err.Error(), "input pipe must not be nil")
	})

	t.Run("Scenario_NilReduce", func(t *testing.T) {
		_, err := flowztkkeyreducechunk.New(srcPipe, flowztkkeyreducechunk.Options[string, int]{}, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "reduce function is required")
	})

	t.Run("Scenario_MissingLessKeyForNonOrderedKey", func(t *testing.T) {
		_, err := flowztkkeyreducechunk.New(customPipe, flowztkkeyreducechunk.Options[customKey, int]{}, func(a, b int) int { return a + b })
		require.Error(t, err)
		require.Contains(t, err.Error(), "LessKey function is required")
	})
}
