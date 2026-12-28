package flowztkwindow_test

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkwindow"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitWindowCustomAccumulator(t *testing.T) {
	type testScenario struct {
		name       string
		input      []int
		batchSize  int
		windowSize int
		wantSums   []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.input, s.batchSize)

		type sumState struct {
			count int
			sum   int
		}

		winPipe := Window(src, Options[int, int, sumState]{
			Name: "sum_window",
			BeginSplit: func(ctx context.Context, info Info) (sumState, SplitConfig, error) {
				return sumState{}, SplitConfig{}, nil
			},
			AccSplit: func(ctx context.Context, info Info, element int, state sumState) (optionalz.Optional[sumState], []int, error) {
				state.count++
				state.sum += element
				if state.count < s.windowSize {
					return optionalz.Present(state), nil, nil
				}
				// Window closed: emit sum and return Empty to reset
				return optionalz.Empty[sumState](), []int{state.sum}, nil
			},
			EndSplit: func(ctx context.Context, info Info, state sumState) ([]int, error) {
				if state.count > 0 {
					return []int{state.sum}, nil
				}
				return nil, nil
			},
		})

		require.Equal(t, src.IsSplitsOrdered(), winPipe.IsSplitsOrdered())
		require.Equal(t, src.IsElementsOrdered(), winPipe.IsElementsOrdered())

		var allSums []int
		splitBuf := make([]flowz.Split[int], 2)

		for {
			n, err := winPipe.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]int, 16)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						allSums = append(allSums, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, s.wantSums, allSums)
	}

	t.Run("Scenario_ExactWindows", func(t *testing.T) {
		check(t, testScenario{
			name:       "9 items chunked by 3 into sums",
			input:      []int{1, 2, 3, 4, 5, 6, 7, 8, 9},
			batchSize:  3,
			windowSize: 3,
			wantSums:   []int{6, 15, 24}, // (1+2+3), (4+5+6), (7+8+9)
		})
	})

	t.Run("Scenario_PartialTrailingWindowFlushedOnEOF", func(t *testing.T) {
		check(t, testScenario{
			name:       "8 items chunked by 3 with trailing partial window",
			input:      []int{1, 2, 3, 4, 5, 6, 7, 8},
			batchSize:  10,
			windowSize: 3,
			wantSums:   []int{6, 15, 15}, // (1+2+3)=6, (4+5+6)=15, trailing (7+8)=15
		})
	})

	t.Run("Scenario_MultiSplitWindowing", func(t *testing.T) {
		check(t, testScenario{
			name:       "2 splits of 4 items each chunked by 3 with trailing partials per split",
			input:      []int{1, 2, 3, 4, 5, 6, 7, 8},
			batchSize:  4,
			windowSize: 3,
			wantSums:   []int{6, 4, 18, 8}, // Split 0: (1+2+3)=6, trailing (4)=4; Split 1: (5+6+7)=18, trailing (8)=8
		})
	})

	t.Run("Scenario_EmptyStream", func(t *testing.T) {
		check(t, testScenario{
			name:       "empty input produces empty output",
			input:      nil,
			batchSize:  5,
			windowSize: 3,
			wantSums:   nil,
		})
	})
}

func TestUnitWindowTumbling(t *testing.T) {
	type testScenario struct {
		name        string
		input       []int
		batchSize   int
		chunkSize   int
		wantBatches [][]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.input, s.batchSize)
		tumblingPipe := Tumbling(src, s.chunkSize)

		var allBatches [][]int
		splitBuf := make([]flowz.Split[[]int], 2)

		for {
			n, err := tumblingPipe.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([][]int, 4)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						for j := 0; j < readN; j++ {
							cp := make([]int, len(dst[j]))
							copy(cp, dst[j])
							allBatches = append(allBatches, cp)
						}
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, s.wantBatches, allBatches)
	}

	t.Run("Scenario_TumblingExactMultiple", func(t *testing.T) {
		check(t, testScenario{
			name:        "6 items into chunks of 2",
			input:       []int{10, 20, 30, 40, 50, 60},
			batchSize:   6,
			chunkSize:   2,
			wantBatches: [][]int{{10, 20}, {30, 40}, {50, 60}},
		})
	})

	t.Run("Scenario_TumblingMultiSplit", func(t *testing.T) {
		check(t, testScenario{
			name:        "6 items in 2 splits of 3 into chunks of 2",
			input:       []int{10, 20, 30, 40, 50, 60},
			batchSize:   3,
			chunkSize:   2,
			wantBatches: [][]int{{10, 20}, {30}, {40, 50}, {60}},
		})
	})

	t.Run("Scenario_TumblingPartialTrailing", func(t *testing.T) {
		check(t, testScenario{
			name:        "5 items into chunks of 2 with trailing remainder",
			input:       []int{1, 2, 3, 4, 5},
			batchSize:   2,
			chunkSize:   2,
			wantBatches: [][]int{{1, 2}, {3, 4}, {5}},
		})
	})
}

func TestUnitWindowSliding(t *testing.T) {
	type testScenario struct {
		name        string
		input       []int
		batchSize   int
		size        int
		slide       int
		wantWindows [][]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.input, s.batchSize)
		slidingPipe := Sliding(src, s.size, s.slide)

		var allWindows [][]int
		splitBuf := make([]flowz.Split[[]int], 2)

		for {
			n, err := slidingPipe.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([][]int, 4)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						for j := 0; j < readN; j++ {
							cp := make([]int, len(dst[j]))
							copy(cp, dst[j])
							allWindows = append(allWindows, cp)
						}
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, s.wantWindows, allWindows)
	}

	t.Run("Scenario_SlidingOverlapping", func(t *testing.T) {
		check(t, testScenario{
			name:        "5 items with size 3 and slide 1",
			input:       []int{1, 2, 3, 4, 5},
			batchSize:   5,
			size:        3,
			slide:       1,
			wantWindows: [][]int{{1, 2, 3}, {2, 3, 4}, {3, 4, 5}, {4, 5}},
		})
	})

	t.Run("Scenario_SlidingSlideEqualsSize", func(t *testing.T) {
		check(t, testScenario{
			name:        "4 items with size 2 and slide 2 (behaves as tumbling)",
			input:       []int{1, 2, 3, 4},
			batchSize:   2,
			size:        2,
			slide:       2,
			wantWindows: [][]int{{1, 2}, {3, 4}},
		})
	})
}

func TestUnitWindowCloseSplitHook(t *testing.T) {
	type testScenario struct {
		name       string
		items      []int
		splitBatch int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.items, s.splitBatch)

		closeCount := 0
		p := New(src, Options[int, int, int]{
			AccSplit: func(ctx context.Context, info Info, element int, state int) (optionalz.Optional[int], []int, error) {
				return optionalz.Present(state + 1), []int{element}, nil
			},
			CloseSplit: func(ctx context.Context, info Info, state int) {
				closeCount++
			},
		})

		splitBuf := make([]flowz.Split[int], 4)
		for {
			n, err := p.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]int, 8)
				for {
					_, rErr := sp.Read(ctx, dst, len(dst))
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		expectedSplits := (len(s.items) + s.splitBatch - 1) / s.splitBatch
		require.Equal(t, expectedSplits, closeCount)
	}

	t.Run("Scenario_CloseSplitInvokedPerSplit", func(t *testing.T) {
		check(t, testScenario{
			name:       "10 items in batches of 3 -> 4 splits closed",
			items:      []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			splitBatch: 3,
		})
	})
}

func TestUnitWindowSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name       string
		totalItems int
		windowSize int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := make([]int, s.totalItems)
		for i := range items {
			items[i] = i + 1
		}

		src := sliceflowz.NewPipe(items, 10)
		tumbling := Tumbling(src, s.windowSize)

		results, err := flowztkcollect.Collect(ctx, tumbling, scheduler.Options{
			MaxRoutines: 4,
		})
		require.NoError(t, err)

		// Verify all items are preserved across all windows
		var reconstructed []int
		for _, batch := range results {
			reconstructed = append(reconstructed, batch...)
		}
		require.Equal(t, items, reconstructed)
	}

	t.Run("Scenario_ConcurrentSchedulerExecution", func(t *testing.T) {
		check(t, testScenario{
			name:       "100 items chunked into windows of 7 across 4 worker routines",
			totalItems: 100,
			windowSize: 7,
		})
	})
}

func TestUnitWindowPanicsAndErrors(t *testing.T) {
	t.Run("nil_input_pipe_panics", func(t *testing.T) {
		require.Panics(t, func() {
			New[int, int, int](nil, Options[int, int, int]{
				AccSplit: func(ctx context.Context, info Info, element int, state int) (optionalz.Optional[int], []int, error) {
					return optionalz.Empty[int](), nil, nil
				},
			})
		})
	})

	t.Run("nil_AccSplit_panics", func(t *testing.T) {
		src := sliceflowz.NewPipe([]int{1, 2, 3}, 1)
		require.Panics(t, func() {
			New[int, int, int](src, Options[int, int, int]{
				AccSplit: nil,
			})
		})
	})

	t.Run("AccSplit_error_propagates", func(t *testing.T) {
		src := sliceflowz.NewPipe([]int{1, 2, 3}, 2)
		p := New(src, Options[int, int, int]{
			AccSplit: func(ctx context.Context, info Info, element int, state int) (optionalz.Optional[int], []int, error) {
				if element == 2 {
					return optionalz.Empty[int](), nil, fmt.Errorf("boom on 2")
				}
				return optionalz.Present(state + 1), []int{element}, nil
			},
		})

		var splitBuf [1]flowz.Split[int]
		n, err := p.ReadSplits(context.Background(), splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		defer sp.Close()

		dst := make([]int, 10)
		_, rErr := sp.Read(context.Background(), dst, len(dst))
		require.Error(t, rErr)
		require.Contains(t, rErr.Error(), "boom on 2")
	})
}
