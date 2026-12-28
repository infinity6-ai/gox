package flowztkreducechunk_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreducechunk"
	"github.com/stretchr/testify/require"
)

func TestUnitReduceChunkBasic(t *testing.T) {
	type testScenario struct {
		name         string
		items        []int
		maxMem       int64
		expectChunks int
		expected     [][]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.items, 100)
		chunkPipe, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			Reduce:    func(a, b int) int { return a }, // Keep first (deduplication)
			MaxMemory: s.maxMem,
			BatchSize: 10,
		})
		require.NoError(t, err)

		var chunks [][]int
		for {
			var splitBuf [1]flowz.Split[int]
			n, rErr := chunkPipe.ReadSplits(ctx, splitBuf[:])
			if rErr == io.EOF && n == 0 {
				break
			}
			require.NoError(t, rErr)
			require.Equal(t, 1, n)

			sp := splitBuf[0]
			require.True(t, sp.IsOrdered())

			var chunkItems []int
			readBuf := make([]int, 64)
			for {
				rn, srErr := sp.Read(ctx, readBuf, len(readBuf))
				if rn > 0 {
					chunkItems = append(chunkItems, readBuf[:rn]...)
				}
				if srErr == io.EOF {
					break
				}
				require.NoError(t, srErr)
			}
			_ = sp.Close()

			// Assert this chunk is internally sorted and deduplicated
			for i := 1; i < len(chunkItems); i++ {
				require.True(t, chunkItems[i-1] < chunkItems[i], "chunk elements must be strictly increasing")
			}
			chunks = append(chunks, chunkItems)
		}

		require.Equal(t, s.expectChunks, len(chunks))
		if s.expected != nil {
			require.Equal(t, s.expected, chunks)
		}
	}

	t.Run("Scenario_DuplicatesSingleChunk", func(t *testing.T) {
		check(t, testScenario{
			name:         "duplicates in single chunk are sorted and deduplicated",
			items:        []int{5, 2, 5, 1, 2, 3},
			maxMem:       1024 * 1024,
			expectChunks: 1,
			expected:     [][]int{{1, 2, 3, 5}},
		})
	})

	t.Run("Scenario_AlreadyUniqueSingleChunk", func(t *testing.T) {
		check(t, testScenario{
			name:         "already unique items sorted",
			items:        []int{9, 1, 5, 3},
			maxMem:       1024 * 1024,
			expectChunks: 1,
			expected:     [][]int{{1, 3, 5, 9}},
		})
	})

	t.Run("Scenario_MultipleChunksByMaxMemory", func(t *testing.T) {
		// Each int is ~8 bytes. 60 ints = 480 bytes. With maxMem = 120 bytes (~15 ints), expect multiple chunks.
		items := make([]int, 60)
		for i := range items {
			items[i] = (60 - i) % 10
		}
		check(t, testScenario{
			name:         "divided into multiple chunks by MaxMemory",
			items:        items,
			maxMem:       120,
			expectChunks: 4,
		})
	})
}

func TestUnitReduceChunkCustomEqual(t *testing.T) {
	type item struct {
		Key   string
		Count int
	}

	type testScenario struct {
		name     string
		input    []item
		expected []item
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, 10)
		chunkPipe, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[item]{
			Less:  func(a, b item) bool { return a.Key < b.Key },
			Equal: func(a, b item) bool { return a.Key == b.Key },
			Reduce: func(a, b item) item {
				return item{Key: a.Key, Count: a.Count + b.Count}
			},
			MaxMemory: 1024 * 1024,
		})
		require.NoError(t, err)

		var splitBuf [1]flowz.Split[item]
		n, err := chunkPipe.ReadSplits(ctx, splitBuf[:])
		if len(s.input) == 0 {
			require.Equal(t, io.EOF, err)
			return
		}
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		defer sp.Close()

		var got []item
		buf := make([]item, 10)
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

	t.Run("Scenario_CustomStructReduction", func(t *testing.T) {
		check(t, testScenario{
			name: "reduces struct items with matching keys",
			input: []item{
				{Key: "banana", Count: 1},
				{Key: "apple", Count: 2},
				{Key: "banana", Count: 3},
				{Key: "apple", Count: 1},
			},
			expected: []item{
				{Key: "apple", Count: 3},
				{Key: "banana", Count: 4},
			},
		})
	})

	t.Run("Scenario_EmptyInput", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty input produces EOF",
			input:    nil,
			expected: nil,
		})
	})
}

func TestUnitReduceChunkValidation(t *testing.T) {
	ctx := context.Background()
	srcPipe := sliceflowz.NewPipe([]int{1, 2, 3}, 10)

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		_, err := flowztkreducechunk.New[int](nil, flowztkreducechunk.Options[int]{
			Less:   func(a, b int) bool { return a < b },
			Reduce: func(a, b int) int { return a + b },
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "input pipe must not be nil")
	})

	t.Run("Scenario_NilLess", func(t *testing.T) {
		_, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[int]{
			Less:   nil,
			Reduce: func(a, b int) int { return a + b },
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Less function is required")
	})

	t.Run("Scenario_NilReduce", func(t *testing.T) {
		_, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[int]{
			Less:   func(a, b int) bool { return a < b },
			Reduce: nil,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "Reduce function is required")
	})

	t.Run("Scenario_NegativeMaxMemory", func(t *testing.T) {
		_, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			Reduce:    func(a, b int) int { return a + b },
			MaxMemory: -1,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "MaxMemory cannot be negative")
	})

	t.Run("Scenario_MetadataAndReadiness", func(t *testing.T) {
		pipe, err := flowztkreducechunk.New(srcPipe, flowztkreducechunk.Options[int]{
			Name:   "custom_reducechunk",
			Less:   func(a, b int) bool { return a < b },
			Reduce: func(a, b int) int { return a + b },
		})
		require.NoError(t, err)
		require.Equal(t, "custom_reducechunk", pipe.GetName())
		require.False(t, pipe.IsSplitsOrdered())
		require.False(t, pipe.IsSplitsStatic())
		require.True(t, pipe.IsElementsOrdered())
		require.False(t, pipe.IsFull())
		require.NotNil(t, pipe.GetMetrics())
		require.GreaterOrEqual(t, pipe.IsReadyNewSplits(), 0)
		if closer, ok := pipe.(io.Closer); ok {
			require.NoError(t, closer.Close())
		}
		_ = ctx
	})
}
