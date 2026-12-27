package flowztkstep_test

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkstep"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitStepBasic(t *testing.T) {
	type testScenario struct {
		name     string
		input    []int
		expected []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe(s.input, 2)

		var beginCalls atomic.Int32
		var endCalls atomic.Int32
		var closeCalls atomic.Int32

		opts := Options[int, string, *int]{
			Name: "step_test",
			BeginSplit: func(ctx context.Context, params SplitParams) (*int, error) {
				beginCalls.Add(1)
				cnt := 0
				return &cnt, nil
			},
			Step: func(ctx context.Context, params SplitParams, state *int, pull flowz.Fetch[int], emit func(ctx context.Context, batch []string) error) error {
				var buf [4]int
				n, err := pull(ctx, buf[:], len(buf))
				if n > 0 {
					out := make([]string, n)
					for i := 0; i < n; i++ {
						out[i] = string(rune('A' + buf[i]))
						*state++
					}
					_ = emit(ctx, out)
				}
				return err
			},
			EndSplit: func(ctx context.Context, params SplitParams, state *int) error {
				endCalls.Add(1)
				return nil
			},
			CloseSplit: func(ctx context.Context, params SplitParams, state *int) {
				closeCalls.Add(1)
			},
		}

		pipe := Step(src, opts)
		require.Equal(t, "step_test", pipe.GetName())

		var results []string
		for {
			var splitBuf [4]flowz.Split[string]
			n, err := pipe.ReadSplits(ctx, splitBuf[:])
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				for {
					var elemBuf [4]string
					rn, rerr := sp.Read(ctx, elemBuf[:], len(elemBuf))
					results = append(results, elemBuf[:rn]...)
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

		require.Equal(t, s.expected, results)
		require.Equal(t, int32(2), beginCalls.Load())
		require.Equal(t, int32(2), endCalls.Load())
		require.Equal(t, int32(2), closeCalls.Load())
	}

	t.Run("step_transforms_items_with_lifecycle", func(t *testing.T) {
		check(t, testScenario{
			name:     "step_transforms_items_with_lifecycle",
			input:    []int{0, 1, 2, 3},
			expected: []string{"A", "B", "C", "D"},
		})
	})
}

func TestUnitStepIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]int{1, 2, 3, 4}, 2)

		stepped := Step(src, Options[int, int, any]{
			Step: func(ctx context.Context, params SplitParams, state any, pull flowz.Fetch[int], emit func(ctx context.Context, batch []int) error) error {
				var inBuf [2]int
				n, err := pull(ctx, inBuf[:], len(inBuf))
				if n > 0 {
					out := make([]int, n)
					for i := 0; i < n; i++ {
						out[i] = inBuf[i] * 100
					}
					_ = emit(ctx, out)
				}
				return err
			},
		})

		collector := flowztkcollect.New(stepped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		results := collector.Items()
		require.Equal(t, []int{100, 200, 300, 400}, results)
	}

	t.Run("step_runs_in_scheduler_pipeline", func(t *testing.T) {
		check(t, testScenario{name: "step_runs_in_scheduler_pipeline"})
	})
}
