package genflowz_test

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitGenPipeSingleSplit(t *testing.T) {
	type testScenario struct {
		name       string
		itemsCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var cursor int
		pipe := genflowz.FromFunc("test_single", func(ctx context.Context, out []int) (int, error) {
			rem := s.itemsCount - cursor
			if rem <= 0 {
				return 0, io.EOF
			}
			count := min(rem, len(out))
			for i := 0; i < count; i++ {
				out[i] = cursor
				cursor++
			}
			return count, nil
		})

		require.Equal(t, "test_single", pipe.GetName())
		require.True(t, pipe.IsSplitsOrdered())
		require.True(t, pipe.IsElementsOrdered())
		require.Equal(t, 1, pipe.IsReadyNewSplits())

		var splits [4]flowz.Split[int]
		n, err := pipe.ReadSplits(ctx, splits[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		// Remaining splits should be EOF
		n2, err2 := pipe.ReadSplits(ctx, splits[:])
		require.Equal(t, io.EOF, err2)
		require.Equal(t, 0, n2)

		sp := splits[0]
		require.True(t, sp.IsOrdered())

		var results []int
		for {
			var buf [10]int
			rn, rErr := sp.Read(ctx, buf[:], len(buf))
			results = append(results, buf[:rn]...)
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}

		require.NoError(t, sp.Close())
		require.Len(t, results, s.itemsCount)
		for i := 0; i < s.itemsCount; i++ {
			require.Equal(t, i, results[i])
		}

		// Ensure ClosePipe was invoked indirectly by active splits hitting zero after EOF
		require.Equal(t, 0, pipe.IsReadyNewSplits())
		totalOpt := pipe.GetSplitTotal()
		require.True(t, totalOpt.IsPresent())
		require.Equal(t, 0, totalOpt.Must())
	}

	t.Run("generates_elements_via_single_split", func(t *testing.T) {
		check(t, testScenario{
			name:       "generates_elements_via_single_split",
			itemsCount: 25,
		})
	})
}

func TestUnitGenPipeLifecycleHooks(t *testing.T) {
	type testScenario struct {
		name        string
		splitCount  int
		itemsPer    int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var beginPipeCalls atomic.Int32
		var beginSplitsCalls atomic.Int32
		var closePipeCalls atomic.Int32

		opts := genflowz.Options[string, *int, string]{
			BeginPipe: func(ctx context.Context) (genflowz.PipeConfig[string], error) {
				beginPipeCalls.Add(1)
				return genflowz.PipeConfig[string]{
					SplitTotal:      optionalz.Present(s.splitCount),
					SplitsOrdered:   false,
					ElementsOrdered: true,
					State:           "global-state",
				}, nil
			},
			BeginSplits: func(ctx context.Context, state genflowz.PipeState[string], out []genflowz.SplitConfig[*int]) (int, error) {
				beginSplitsCalls.Add(1)
				require.Equal(t, "global-state", state.State)
				
				count := min(s.splitCount, len(out))
				for i := 0; i < count; i++ {
					v := 0
					out[i] = genflowz.SplitConfig[*int]{
						State: &v,
					}
				}
				s.splitCount -= count
				if s.splitCount <= 0 {
					return count, io.EOF
				}
				return count, nil
			},
			EmitElements: func(ctx context.Context, state genflowz.SplitState[*int, string], out []string) (int, error) {
				require.Equal(t, "global-state", state.Pipe.State)
				rem := s.itemsPer - *state.State
				if rem <= 0 {
					return 0, io.EOF
				}
				count := min(rem, len(out))
				for i := 0; i < count; i++ {
					out[i] = "item"
					*state.State++
				}
				return count, nil
			},
			EndSplit: func(ctx context.Context, state genflowz.SplitState[*int, string], out []string) (int, error) {
				if len(out) > 0 {
					out[0] = "trailer"
					return 1, io.EOF
				}
				return 0, io.EOF
			},
			ClosePipe: func(ctx context.Context, state genflowz.PipeState[string]) {
				closePipeCalls.Add(1)
			},
		}

		pipe := genflowz.New(opts)
		require.False(t, pipe.IsSplitsOrdered())
		
		totalOpt := pipe.GetSplitTotal()
		require.True(t, totalOpt.IsPresent())
		require.Equal(t, 2, totalOpt.Must())

		var allItems []string
		for {
			var dst [5]flowz.Split[string]
			n, err := pipe.ReadSplits(ctx, dst[:])
			
			for i := 0; i < n; i++ {
				sp := dst[i]
				for {
					var buf [3]string
					rn, rerr := sp.Read(ctx, buf[:], len(buf))
					allItems = append(allItems, buf[:rn]...)
					if rerr == io.EOF {
						break
					}
					require.NoError(t, rerr)
				}
				require.NoError(t, sp.Close())
			}

			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		require.Equal(t, int32(1), beginPipeCalls.Load())
		require.Equal(t, int32(1), closePipeCalls.Load())
		
		// 2 splits * (3 items + 1 trailer)
		require.Len(t, allItems, 8)
	}

	t.Run("exercises_full_multisplit_lifecycle", func(t *testing.T) {
		check(t, testScenario{
			name:       "exercises_full_multisplit_lifecycle",
			splitCount: 2,
			itemsPer:   3,
		})
	})
}

func TestUnitGenPipeIntegration(t *testing.T) {
	type testScenario struct {
		name       string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var cursor int
		src := genflowz.FromFunc("nums", func(ctx context.Context, out []int) (int, error) {
			rem := 10 - cursor
			if rem <= 0 {
				return 0, io.EOF
			}
			count := min(rem, len(out))
			for i := 0; i < count; i++ {
				out[i] = cursor
				cursor++
			}
			return count, nil
		})

		mapped := flowztkmap.Map(src, func(x int) int { return x * 10 })
		collector := flowztkcollect.New(mapped)

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		results := collector.Items()
		require.Len(t, results, 10)
		require.Equal(t, []int{0, 10, 20, 30, 40, 50, 60, 70, 80, 90}, results)
	}

	t.Run("generator_integrates_with_scheduler", func(t *testing.T) {
		check(t, testScenario{name: "generator_integrates_with_scheduler"})
	})
}
