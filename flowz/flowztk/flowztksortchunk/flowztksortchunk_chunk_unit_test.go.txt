package flowztksortchunk_test

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksortchunk"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitSortChunkBasic(t *testing.T) {
	type testScenario struct {
		name         string
		items        []int
		maxMem       int64
		expectChunks int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.items, 100)
		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[int]{
			Less:      func(a, b int) bool { return a < b },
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

			// Assert this chunk is internally sorted
			for i := 1; i < len(chunkItems); i++ {
				require.True(t, chunkItems[i-1] <= chunkItems[i], "chunk elements must be sorted")
			}
			chunks = append(chunks, chunkItems)
		}

		require.Equal(t, s.expectChunks, len(chunks))

		// Total items preserved
		totalCount := 0
		for _, c := range chunks {
			totalCount += len(c)
		}
		require.Equal(t, len(s.items), totalCount)
	}

	t.Run("Scenario_UnsortedSingleChunk", func(t *testing.T) {
		check(t, testScenario{
			name:         "unsorted fits in single chunk",
			items:        []int{5, 2, 8, 1, 9, 3},
			maxMem:       1024 * 1024,
			expectChunks: 1,
		})
	})

	t.Run("Scenario_MultipleChunksByMaxMemory", func(t *testing.T) {
		// Each int is ~8 bytes. 100 ints = 800 bytes. With maxMem = 160 bytes (~20 ints), expect ~5 chunks.
		items := make([]int, 100)
		for i := range items {
			items[i] = 100 - i
		}
		check(t, testScenario{
			name:         "divided into multiple chunks by MaxMemory",
			items:        items,
			maxMem:       160,
			expectChunks: 5,
		})
	})
}

func TestUnitSortChunkMultiSplit(t *testing.T) {
	type testScenario struct {
		name         string
		splits       [][]int
		maxMem       int64
		expectChunks int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splits {
			sp := flowz.NewSliceSplit(spData, false)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		chunkPipe, err := flowztksortchunk.New(pw.GetPipe(), flowztksortchunk.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			MaxMemory: s.maxMem,
			BatchSize: 16,
		})
		require.NoError(t, err)

		chunkCount := 0
		totalElements := 0
		for {
			var splitBuf [1]flowz.Split[int]
			n, rErr := chunkPipe.ReadSplits(ctx, splitBuf[:])
			if rErr == io.EOF && n == 0 {
				break
			}
			require.NoError(t, rErr)
			require.Equal(t, 1, n)

			sp := splitBuf[0]
			chunkCount++

			var items []int
			buf := make([]int, 32)
			for {
				rn, srErr := sp.Read(ctx, buf, len(buf))
				if rn > 0 {
					items = append(items, buf[:rn]...)
				}
				if srErr == io.EOF {
					break
				}
				require.NoError(t, srErr)
			}
			_ = sp.Close()

			for i := 1; i < len(items); i++ {
				require.True(t, items[i-1] <= items[i])
			}
			totalElements += len(items)
		}

		require.Equal(t, s.expectChunks, chunkCount)

		expectedTotal := 0
		for _, sp := range s.splits {
			expectedTotal += len(sp)
		}
		require.Equal(t, expectedTotal, totalElements)
	}

	t.Run("Scenario_SkewedSplitsOneLargeTwoSmall", func(t *testing.T) {
		// Split 1 has 50 items (400 bytes, maxMem=160 -> 3 chunks)
		// Split 2 has 2 items (1 chunk)
		// Split 3 has 2 items (1 chunk)
		// Total chunks = 5
		largeSplit := make([]int, 50)
		for i := range largeSplit {
			largeSplit[i] = 1000 - i
		}

		check(t, testScenario{
			name:         "skewed splits: one large split and two small splits",
			splits:       [][]int{largeSplit, {3, 1}, {10, 2}},
			maxMem:       160,
			expectChunks: 5,
		})
	})
}

func TestUnitSortChunkEmpty(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		srcPipe := sliceflowz.NewPipe([]int{}, 10)
		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[int]{
			Less: func(a, b int) bool { return a < b },
		})
		require.NoError(t, err)

		var splitBuf [1]flowz.Split[int]
		n, rErr := chunkPipe.ReadSplits(ctx, splitBuf[:])
		require.Equal(t, io.EOF, rErr)
		require.Equal(t, 0, n)
	}

	t.Run("Scenario_EmptyPipe", func(t *testing.T) {
		check(t, testScenario{name: "empty pipe returns EOF immediately"})
	})
}

func TestUnitSortChunkOversizedItem(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// MaxMemory is 1 byte, but each string is > 1 byte.
		// The stage must not hang and must emit each item.
		items := []string{"long_string_1", "long_string_2", "long_string_3"}
		srcPipe := sliceflowz.NewPipe(items, 1)

		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[string]{
			Less:      func(a, b string) bool { return a < b },
			MaxMemory: 1, // smaller than any item
		})
		require.NoError(t, err)

		var collected []string
		for {
			var splitBuf [1]flowz.Split[string]
			n, rErr := chunkPipe.ReadSplits(ctx, splitBuf[:])
			if rErr == io.EOF && n == 0 {
				break
			}
			require.NoError(t, rErr)

			sp := splitBuf[0]
			buf := make([]string, 10)
			rn, _ := sp.Read(ctx, buf, len(buf))
			collected = append(collected, buf[:rn]...)
			_ = sp.Close()
		}

		require.ElementsMatch(t, items, collected)
	}

	t.Run("Scenario_OversizedItemAccepted", func(t *testing.T) {
		check(t, testScenario{name: "elements exceeding MaxMemory are accepted without hang"})
	})
}

func TestUnitSortChunkInvalidOptions(t *testing.T) {
	type testScenario struct {
		name    string
		pipe    flowz.Pipe[int]
		opts    flowztksortchunk.Options[int]
		wantErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		_, err := flowztksortchunk.New(s.pipe, s.opts)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.wantErr)
	}

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		check(t, testScenario{
			name:    "nil pipe returns error",
			pipe:    nil,
			opts:    flowztksortchunk.Options[int]{Less: func(a, b int) bool { return a < b }},
			wantErr: "input pipe must not be nil",
		})
	})

	t.Run("Scenario_NilLessFunc", func(t *testing.T) {
		srcPipe := sliceflowz.NewPipe([]int{1}, 1)
		check(t, testScenario{
			name:    "nil less returns error",
			pipe:    srcPipe,
			opts:    flowztksortchunk.Options[int]{Less: nil},
			wantErr: "Less function is required",
		})
	})

	t.Run("Scenario_NegativeMaxMemory", func(t *testing.T) {
		srcPipe := sliceflowz.NewPipe([]int{1}, 1)
		check(t, testScenario{
			name:    "negative MaxMemory returns error",
			pipe:    srcPipe,
			opts:    flowztksortchunk.Options[int]{Less: func(a, b int) bool { return a < b }, MaxMemory: -5},
			wantErr: "MaxMemory cannot be negative",
		})
	})
}

func TestUnitSortChunkMetadataAndConcurrency(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		srcPipe := sliceflowz.NewPipe([]int{3, 1, 2}, 10)
		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[int]{
			Name:        "my_chunk_stage",
			Less:        func(a, b int) bool { return a < b },
			Concurrency: 8,
		})
		require.NoError(t, err)

		require.Equal(t, "my_chunk_stage", chunkPipe.GetName())
		require.True(t, chunkPipe.IsElementsOrdered())
		require.False(t, chunkPipe.IsSplitsStatic())
		require.False(t, chunkPipe.IsFull())
		require.Equal(t, 8, chunkPipe.IsReadyNewSplits())

		// Read split
		var splitBuf [1]flowz.Split[int]
		n, err := chunkPipe.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)
		_ = splitBuf[0].Close()

		metrics := chunkPipe.GetMetrics()
		require.True(t, metrics.ElementsOut > 0)
	}

	t.Run("Scenario_MetadataAndReadiness", func(t *testing.T) {
		check(t, testScenario{name: "stage exposes metadata, readiness, and metrics"})
	})
}

func TestUnitSortChunkConcurrentReads(t *testing.T) {
	type testScenario struct {
		name     string
		itemCnt  int
		routines int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := make([]int, s.itemCnt)
		for i := range items {
			items[i] = s.itemCnt - i
		}

		srcPipe := sliceflowz.NewPipe(items, 100)
		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[int]{
			Less:        func(a, b int) bool { return a < b },
			MaxMemory:   800, // ~100 items per chunk
			Concurrency: s.routines,
		})
		require.NoError(t, err)

		var mu sync.Mutex
		var allChunks [][]int
		var wg sync.WaitGroup

		for w := 0; w < s.routines; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					var splitBuf [1]flowz.Split[int]
					n, rErr := chunkPipe.ReadSplits(ctx, splitBuf[:])
					if rErr == io.EOF && n == 0 {
						return
					}
					if rErr != nil {
						return
					}
					if n == 0 {
						continue
					}

					sp := splitBuf[0]
					var chunkItems []int
					buf := make([]int, 64)
					for {
						rn, srErr := sp.Read(ctx, buf, len(buf))
						if rn > 0 {
							chunkItems = append(chunkItems, buf[:rn]...)
						}
						if srErr == io.EOF {
							break
						}
						if srErr != nil {
							break
						}
					}
					_ = sp.Close()

					// Check internally sorted
					for i := 1; i < len(chunkItems); i++ {
						if chunkItems[i-1] > chunkItems[i] {
							t.Errorf("chunk out of order: %d > %d", chunkItems[i-1], chunkItems[i])
						}
					}

					mu.Lock()
					allChunks = append(allChunks, chunkItems)
					mu.Unlock()
				}
			}()
		}

		wg.Wait()

		totalRecovered := 0
		for _, c := range allChunks {
			totalRecovered += len(c)
		}
		require.Equal(t, s.itemCnt, totalRecovered)
	}

	t.Run("Scenario_ParallelWorkersDrainingChunks", func(t *testing.T) {
		check(t, testScenario{
			name:     "multiple workers drain chunks in parallel",
			itemCnt:  1000,
			routines: 4,
		})
	})
}

func TestUnitSortChunkWithCollector(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		items := []int{9, 4, 2, 7, 1, 8, 3, 5, 6}
		srcPipe := sliceflowz.NewPipe(items, 10)
		chunkPipe, err := flowztksortchunk.New(srcPipe, flowztksortchunk.Options[int]{
			Less:      func(a, b int) bool { return a < b },
			MaxMemory: 24, // ~3 items per chunk
		})
		require.NoError(t, err)

		collector := flowztkcollect.New(chunkPipe)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err = sched.Run(ctx)
		require.NoError(t, err)

		collected := collector.Items()
		require.Len(t, collected, len(items))
		// All items present
		require.ElementsMatch(t, items, collected)
	}

	t.Run("Scenario_CollectorDrainsAllChunks", func(t *testing.T) {
		check(t, testScenario{name: "collector task drains all chunk splits through scheduler"})
	})
}
