package flowztktransformn_test

import (
	"container/heap"
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztktransformn"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitTransformNZip2(t *testing.T) {
	type testScenario struct {
		name          string
		input1        []int
		input2        []int
		expectedReady int
		expected      []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe(s.input1, 2)
		p2 := sliceflowz.NewPipe(s.input2, 2)

		zipped := Zip2(p1, p2, func(a, b int) int {
			return a + b
		})

		require.True(t, zipped.IsSplitsOrdered())
		require.True(t, zipped.IsElementsOrdered())
		require.Equal(t, s.expectedReady, zipped.IsReadyNewSplits())

		var results []int
		for {
			var splitBuf [4]flowz.Split[int]
			n, err := zipped.ReadSplits(ctx, splitBuf[:])
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				for {
					var elemBuf [8]int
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
	}

	t.Run("zip2_pairs_streams_of_equal_length", func(t *testing.T) {
		check(t, testScenario{
			name:          "zip2_pairs_streams_of_equal_length",
			input1:        []int{1, 2, 3, 4},
			input2:        []int{10, 20, 30, 40},
			expectedReady: 2,
			expected:      []int{11, 22, 33, 44},
		})
	})

	t.Run("zip2_stops_when_shorter_stream_ends", func(t *testing.T) {
		check(t, testScenario{
			name:          "zip2_stops_when_shorter_stream_ends",
			input1:        []int{1, 2},
			input2:        []int{10, 20, 30, 40},
			expectedReady: 1,
			expected:      []int{11, 22},
		})
	})
}

// Min-heap item for K-Way Merge test
type item struct {
	val    int
	branch int
}

type itemHeap []item

func (h itemHeap) Len() int           { return len(h) }
func (h itemHeap) Less(i, j int) bool { return h[i].val < h[j].val }
func (h itemHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *itemHeap) Push(x any)        { *h = append(*h, x.(item)) }
func (h *itemHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[0 : n-1]
	return x
}

type kWayMergeState struct {
	h       itemHeap
	primed  bool
	buffers [][]int
}

func TestUnitTransformNKWayMerge(t *testing.T) {
	type testScenario struct {
		name     string
		branches [][]int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		pipes := make([]flowz.Pipe[int], len(s.branches))
		for i, b := range s.branches {
			pipes[i] = sliceflowz.NewPipe(b, len(b))
		}

		opts := Options[int, int, *kWayMergeState, any]{
			Name:      "kway_merge",
			Readiness: ReadinessAll,
			BeginSplits: func(ctx context.Context, state PipeState[any], in [][]flowz.SplitInfo, out []SplitConfig[*kWayMergeState]) (int, error) {
				for i := range out {
					out[i] = SplitConfig[*kWayMergeState]{
						State: &kWayMergeState{
							buffers: make([][]int, len(s.branches)),
						},
					}
				}
				return len(out), nil
			},
			EmitElements: func(ctx context.Context, state SplitState[int, *kWayMergeState, any], out []int) (int, error) {
				kms := state.State

				// Prime heap with 1 item from each branch if not yet primed
				if !kms.primed {
					heap.Init(&kms.h)
					for b := range state.Fetches {
						var single [1]int
						n, err := state.Fetches[b](ctx, single[:], 1)
						if n > 0 {
							heap.Push(&kms.h, item{val: single[0], branch: b})
						} else if err != nil && err != io.EOF {
							return 0, fmt.Errorf("prime branch %d: %w", b, err)
						}
					}
					kms.primed = true
				}

				written := 0
				for written < len(out) && kms.h.Len() > 0 {
					top := heap.Pop(&kms.h).(item)
					out[written] = top.val
					written++

					// Refill from the same branch
					var single [1]int
					n, err := state.Fetches[top.branch](ctx, single[:], 1)
					if n > 0 {
						heap.Push(&kms.h, item{val: single[0], branch: top.branch})
					} else if err != nil && err != io.EOF {
						return written, fmt.Errorf("refill branch %d: %w", top.branch, err)
					}
				}

				if kms.h.Len() == 0 {
					return written, io.EOF
				}
				return written, nil
			},
		}

		merged := New(pipes, opts)
		require.Equal(t, "kway_merge", merged.GetName())

		var results []int
		for {
			var splitBuf [4]flowz.Split[int]
			n, err := merged.ReadSplits(ctx, splitBuf[:])
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				for {
					var elemBuf [16]int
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
	}

	t.Run("kway_merge_sorts_three_sorted_streams", func(t *testing.T) {
		check(t, testScenario{
			name: "kway_merge_sorts_three_sorted_streams",
			branches: [][]int{
				{1, 4, 7},
				{2, 5, 8},
				{3, 6, 9},
			},
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8, 9},
		})
	})
}

func TestUnitTransformNLifecycle(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var beginPipeCalls atomic.Int32
		var closePipeCalls atomic.Int32
		var beginSplitsCalls atomic.Int32
		var closeSplitCalls atomic.Int32
		var endSplitCalls atomic.Int32

		p1 := sliceflowz.NewPipe([]string{"a", "b"}, 1)
		p2 := sliceflowz.NewPipe([]string{"1", "2"}, 1)

		opts := Options[string, string, string, string]{
			Name: "lifecycle_test",
			BeginPipe: func(ctx context.Context, params PipeParams) (PipeConfig[string], error) {
				beginPipeCalls.Add(1)
				require.Len(t, params.InputPipes, 2)
				require.NotNil(t, params.OutputPipe)
				return PipeConfig[string]{
					SplitTotal:      optionalz.Present(2),
					SplitsOrdered:   true,
					ElementsOrdered: true,
					State:           "pipe_state",
				}, nil
			},
			ClosePipe: func(ctx context.Context, state PipeState[string]) {
				closePipeCalls.Add(1)
				require.Equal(t, "pipe_state", state.State)
			},
			BeginSplits: func(ctx context.Context, state PipeState[string], in [][]flowz.SplitInfo, out []SplitConfig[string]) (int, error) {
				beginSplitsCalls.Add(1)
				for i := range out {
					out[i] = SplitConfig[string]{
						State: "split_state",
					}
				}
				return len(out), nil
			},
			EmitElements: func(ctx context.Context, state SplitState[string, string, string], out []string) (int, error) {
				require.Equal(t, "pipe_state", state.Pipe.State)
				require.Equal(t, "split_state", state.State)

				var b1, b2 [1]string
				n1, _ := state.Fetches[0](ctx, b1[:], 1)
				n2, _ := state.Fetches[1](ctx, b2[:], 1)

				if n1 > 0 && n2 > 0 {
					out[0] = b1[0] + b2[0]
					return 1, nil
				}
				return 0, io.EOF
			},
			EndSplit: func(ctx context.Context, state SplitState[string, string, string], out []string) (int, error) {
				endSplitCalls.Add(1)
				if len(out) > 0 {
					out[0] = "tail"
					return 1, io.EOF
				}
				return 0, io.EOF
			},
			CloseSplit: func(ctx context.Context, state SplitState[string, string, string]) {
				closeSplitCalls.Add(1)
			},
		}

		pipe := New([]flowz.Pipe[string]{p1, p2}, opts)
		require.Equal(t, "lifecycle_test", pipe.GetName())
		require.Equal(t, 2, pipe.IsReadyNewSplits())
		require.False(t, pipe.IsFull())

		var allItems []string
		for {
			var splitBuf [2]flowz.Split[string]
			n, err := pipe.ReadSplits(ctx, splitBuf[:])
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				for {
					var elemBuf [4]string
					rn, rerr := sp.Read(ctx, elemBuf[:], len(elemBuf))
					allItems = append(allItems, elemBuf[:rn]...)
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
		require.Equal(t, int32(2), closeSplitCalls.Load())
		require.Equal(t, int32(2), endSplitCalls.Load())
		require.Equal(t, []string{"a1", "tail", "b2", "tail"}, allItems)
	}

	t.Run("verifies_full_lifecycle_callbacks", func(t *testing.T) {
		check(t, testScenario{name: "verifies_full_lifecycle_callbacks"})
	})
}

func TestUnitTransformNIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe([]int{1, 2, 3}, 2)
		p2 := sliceflowz.NewPipe([]int{10, 20, 30}, 2)

		zipped := Zip2(p1, p2, func(a, b int) int {
			return a * b
		})

		collector := flowztkcollect.New(zipped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		results := collector.Items()
		require.Equal(t, []int{10, 40, 90}, results)
	}

	t.Run("integrates_with_scheduler_and_collector", func(t *testing.T) {
		check(t, testScenario{name: "integrates_with_scheduler_and_collector"})
	})
}

type trackSplit struct {
	flowz.Split[int]
	closed bool
}

func (ts *trackSplit) Close() error {
	ts.closed = true
	return nil
}

type singleSplitPipe struct {
	flowz.Pipe[int]
	split flowz.Split[int]
}

func (p *singleSplitPipe) ReadSplits(ctx context.Context, dst []flowz.Split[int]) (int, error) {
	if p.split != nil {
		dst[0] = p.split
		p.split = nil
		return 1, nil
	}
	return 0, io.EOF
}

func TestUnitTransformNDeferzCleanupOnBeginSplitsError(t *testing.T) {
	ctx := context.Background()
	rawSp1 := flowz.NewSliceSplit([]int{1, 2}, true)
	rawSp2 := flowz.NewSliceSplit([]int{3, 4}, true)
	ts1 := &trackSplit{Split: rawSp1}
	ts2 := &trackSplit{Split: rawSp2}

	p1 := &singleSplitPipe{split: ts1}
	p2 := &singleSplitPipe{split: ts2}

	outPipe := New([]flowz.Pipe[int]{p1, p2}, Options[int, int, struct{}, struct{}]{
		BeginSplits: func(ctx context.Context, state PipeState[struct{}], in [][]flowz.SplitInfo, out []SplitConfig[struct{}]) (int, error) {
			return 0, io.ErrUnexpectedEOF
		},
	})

	var splitBuf [1]flowz.Split[int]
	_, err := outPipe.ReadSplits(ctx, splitBuf[:])
	require.Error(t, err)
	require.True(t, ts1.closed, "deferz must close split from branch 0 when BeginSplits returns error")
	require.True(t, ts2.closed, "deferz must close split from branch 1 when BeginSplits returns error")
}
