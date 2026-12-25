package flowztkproduce

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mockstate"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitProducer(t *testing.T) {
	type testScenario struct {
		name                 string
		descriptors          [][]int
		splitsOrdered        bool
		expectedTotalItems   int
		expectedOrderedItems []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		type SourceState struct {
			mu               sync.Mutex
			cursor           int
			descriptors      [][]int
			beginCall        atomic.Int32
			endCall          atomic.Int32
			deferProduceCall atomic.Int32
			endSplitCall     atomic.Int32
			deferSplitCall   atomic.Int32
		}

		var st *SourceState

		opts := Options[int, *SourceState, []int]{
			DefaultControl: Control{
				MaxConcurrency:  4,
				SplitsOrdered:   s.splitsOrdered,
				ElementsOrdered: true,
			},
			BeginProduce: func(ctx context.Context) (*SourceState, Control, error) {
				st = &SourceState{
					descriptors: s.descriptors,
				}
				st.beginCall.Add(1)
				return st, Control{}, nil
			},
			NextSplit: func(ctx context.Context, params PipeParams, src *SourceState) (optionalz.Optional[[]int], error) {
				src.mu.Lock()
				defer src.mu.Unlock()
				if src.cursor >= len(src.descriptors) {
					return optionalz.Empty[[]int](), nil
				}
				item := src.descriptors[src.cursor]
				src.cursor++
				return optionalz.Present(item), nil
			},
			Produce: func(ctx context.Context, params SplitParams, desc []int, emit func([]int) error) error {
				if len(desc) > 0 {
					if err := emit(desc); err != nil {
						return fmt.Errorf("emit: %w", err)
					}
				}
				return nil
			},
			EndSplit: func(ctx context.Context, params SplitParams, desc []int) error {
				st.endSplitCall.Add(1)
				return nil
			},
			DeferSplit: func(ctx context.Context, params SplitParams, desc []int) {
				st.deferSplitCall.Add(1)
			},
			EndProduce: func(ctx context.Context, params PipeParams, src *SourceState) error {
				src.endCall.Add(1)
				return nil
			},
			DeferProduce: func(ctx context.Context, params PipeParams, src *SourceState) {
				src.deferProduceCall.Add(1)
			},
		}

		items, err := Collect(ctx, opts, scheduler.Options{MaxRoutines: 4})
		require.NoError(t, err)
		require.Equal(t, s.expectedTotalItems, len(items))
		require.Equal(t, int32(1), st.beginCall.Load())
		require.Equal(t, int32(1), st.endCall.Load())
		require.Equal(t, int32(1), st.deferProduceCall.Load())
		require.Equal(t, len(s.descriptors), int(st.endSplitCall.Load()))
		require.Equal(t, len(s.descriptors), int(st.deferSplitCall.Load()))

		if len(s.expectedOrderedItems) == 0 {
			require.Empty(t, items)
		} else if s.splitsOrdered {
			require.Equal(t, s.expectedOrderedItems, items)
		} else {
			sortedExpected := make([]int, len(s.expectedOrderedItems))
			copy(sortedExpected, s.expectedOrderedItems)
			sort.Ints(sortedExpected)

			sortedActual := make([]int, len(items))
			copy(sortedActual, items)
			sort.Ints(sortedActual)

			require.Equal(t, sortedExpected, sortedActual)
		}
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:                 "empty descriptors yields empty output",
			descriptors:          nil,
			splitsOrdered:        true,
			expectedTotalItems:   0,
			expectedOrderedItems: nil,
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:                 "single descriptor emits exact batch",
			descriptors:          [][]int{{1, 2, 3, 4, 5}},
			splitsOrdered:        true,
			expectedTotalItems:   5,
			expectedOrderedItems: []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Scenario_MultiSplit_Ordered", func(t *testing.T) {
		check(t, testScenario{
			name:                 "multiple descriptors maintain strict split order when ordered",
			descriptors:          [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			splitsOrdered:        true,
			expectedTotalItems:   8,
			expectedOrderedItems: []int{1, 2, 3, 4, 5, 6, 7, 8},
		})
	})

	t.Run("Scenario_MultiSplit_Unordered", func(t *testing.T) {
		check(t, testScenario{
			name:                 "unordered descriptors collect all elements without ordering requirement",
			descriptors:          [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			splitsOrdered:        false,
			expectedTotalItems:   8,
			expectedOrderedItems: []int{1, 2, 3, 4, 5, 6, 7, 8},
		})
	})
}

func TestUnitProducerOrderingFlags(t *testing.T) {
	optsOrdered := Options[int, *int, int]{
		DefaultControl: Control{
			SplitsOrdered:   true,
			ElementsOrdered: true,
		},
	}
	_, pipeOrdered := New(optsOrdered)
	require.True(t, pipeOrdered.IsSplitsOrdered())
	require.True(t, pipeOrdered.IsElementsOrdered())

	optsUnordered := Options[int, *int, int]{
		DefaultControl: Control{
			SplitsOrdered:   false,
			ElementsOrdered: false,
		},
	}
	_, pipeUnordered := New(optsUnordered)
	require.False(t, pipeUnordered.IsSplitsOrdered())
	require.False(t, pipeUnordered.IsElementsOrdered())
}

func TestUnitProducerBackpressure(t *testing.T) {
	ctx := context.Background()

	opts := Options[int, *int, int]{
		DefaultControl: Control{
			MaxConcurrency:   2,
			MaxPendingSplits: 2,
			SplitsOrdered:    true,
		},
		BeginProduce: func(ctx context.Context) (*int, Control, error) { return new(int), Control{}, nil },
		NextSplit:    func(ctx context.Context, params PipeParams, src *int) (optionalz.Optional[int], error) { return optionalz.Present(1), nil },
		Produce:      func(ctx context.Context, params SplitParams, desc int, emit func([]int) error) error { return nil },
	}

	p, _ := New(opts)
	st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	p.SetState(st)

	// Artificially populate pending splits to hit MaxPendingSplits ceiling
	func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.pending[1] = []flowz.Split[int]{flowz.NewSliceSplit([]int{10}, true)}
		p.pending[2] = []flowz.Split[int]{flowz.NewSliceSplit([]int{20}, true)}
	}()

	require.Equal(t, 0, p.RoutineDemand(ctx), "expected backpressure to halt RoutineDemand when pending ceiling reached")

	// Clear pending splits
	func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.pending, 1)
		delete(p.pending, 2)
	}()

	require.True(t, p.RoutineDemand(ctx) > 0, "demand should become positive once pending ceiling is cleared")
}

func TestUnitProducerConcurrencyScaling(t *testing.T) {
	ctx := context.Background()

	// A. Unconstrained: MaxConcurrency = 0 (defaults to 4 target)
	pUnconstrained, _ := New(Options[int, *int, int]{})
	st1 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	pUnconstrained.SetState(st1)
	require.Equal(t, 4, pUnconstrained.RoutineDemand(ctx), "unconstrained producer should default demand to 4")

	// B. Constrained: MaxConcurrency = 2
	pConstrained, _ := New(Options[int, *int, int]{
		DefaultControl: Control{
			MaxConcurrency: 2,
		},
	})
	st2 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	pConstrained.SetState(st2)
	require.Equal(t, 2, pConstrained.RoutineDemand(ctx), "constrained producer should cap demand at MaxConcurrency")
}

func TestUnitProducerErrors(t *testing.T) {
	type testScenario struct {
		name          string
		hookToFail    string
		expectedError string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		calledCount := 0
		opts := Options[int, *int, int]{
			BeginProduce: func(ctx context.Context) (*int, Control, error) {
				if s.hookToFail == "BeginProduce" {
					return nil, Control{}, fmt.Errorf("injected BeginProduce err")
				}
				return new(int), Control{}, nil
			},
			NextSplit: func(ctx context.Context, params PipeParams, src *int) (optionalz.Optional[int], error) {
				if s.hookToFail == "NextSplit" {
					return optionalz.Empty[int](), fmt.Errorf("injected NextSplit err")
				}
				if calledCount > 0 {
					return optionalz.Empty[int](), nil
				}
				calledCount++
				return optionalz.Present(42), nil
			},
			Produce: func(ctx context.Context, params SplitParams, desc int, emit func([]int) error) error {
				if s.hookToFail == "Produce" {
					return fmt.Errorf("injected Produce err")
				}
				return emit([]int{desc})
			},
			EndSplit: func(ctx context.Context, params SplitParams, desc int) error {
				if s.hookToFail == "EndSplit" {
					return fmt.Errorf("injected EndSplit err")
				}
				return nil
			},
			DeferSplit: func(ctx context.Context, params SplitParams, desc int) {
			},
			EndProduce: func(ctx context.Context, params PipeParams, src *int) error {
				if s.hookToFail == "EndProduce" {
					return fmt.Errorf("injected EndProduce err")
				}
				return nil
			},
			DeferProduce: func(ctx context.Context, params PipeParams, src *int) {
			},
		}

		_, err := Collect(ctx, opts, scheduler.Options{MaxRoutines: 1})
		require.Error(t, err)
		require.Contains(t, err.Error(), s.expectedError)
	}

	t.Run("Scenario_BeginProduceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on BeginProduce",
			hookToFail:    "BeginProduce",
			expectedError: "injected BeginProduce err",
		})
	})

	t.Run("Scenario_NextSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on NextSplit",
			hookToFail:    "NextSplit",
			expectedError: "injected NextSplit err",
		})
	})

	t.Run("Scenario_ProduceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on Produce",
			hookToFail:    "Produce",
			expectedError: "injected Produce err",
		})
	})

	t.Run("Scenario_EndSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on EndSplit",
			hookToFail:    "EndSplit",
			expectedError: "injected EndSplit err",
		})
	})

	t.Run("Scenario_EndProduceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on EndProduce",
			hookToFail:    "EndProduce",
			expectedError: "injected EndProduce err",
		})
	})
}

func TestUnitProducerLifecycleManual(t *testing.T) {
	ctx := context.Background()

	cursor := 0
	descriptors := [][]int{{10, 20}, {30, 40}}

	opts := Options[int, *int, []int]{
		BeginProduce: func(ctx context.Context) (*int, Control, error) {
			return new(int), Control{SplitsOrdered: true}, nil
		},
		NextSplit: func(ctx context.Context, params PipeParams, src *int) (optionalz.Optional[[]int], error) {
			if cursor >= len(descriptors) {
				return optionalz.Empty[[]int](), nil
			}
			val := descriptors[cursor]
			cursor++
			return optionalz.Present(val), nil
		},
		Produce: func(ctx context.Context, params SplitParams, desc []int, emit func([]int) error) error {
			return emit(desc)
		},
	}

	p, pipe := New(opts)
	st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	p.SetState(st)

	require.True(t, p.RoutineDemand(ctx) > 0)

	// Manual execution of lifecycle without scheduler
	require.NoError(t, p.RunBegin(ctx))

	for {
		err := p.RunOne(ctx)
		if err == io.EOF {
			st.SetStatus(task.StatusFinalized)
			break
		}
		require.NoError(t, err)
	}

	require.NoError(t, p.RunFinalize(ctx))

	// Read all splits from pipe to verify contents
	var collected []int
	for {
		var splitBuf [1]flowz.Split[int]
		n, err := pipe.ReadSplits(ctx, splitBuf[:])
		if err == io.EOF && n == 0 {
			break
		}
		require.NoError(t, err)
		sp := splitBuf[0]
		elemBuf := make([]int, 10)
		for {
			en, eErr := sp.Read(ctx, elemBuf, len(elemBuf))
			collected = append(collected, elemBuf[:en]...)
			if eErr == io.EOF {
				break
			}
			require.NoError(t, eErr)
		}
		require.NoError(t, sp.Close())
	}

	require.Equal(t, []int{10, 20, 30, 40}, collected)
}
