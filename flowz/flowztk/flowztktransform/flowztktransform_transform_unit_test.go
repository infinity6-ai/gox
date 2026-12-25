package flowztktransform

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mockstate"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitTransform(t *testing.T) {
	type testScenario struct {
		name                 string
		inputSplits          [][]int
		splitsOrdered        bool
		ignoreSplitsOrdering bool
		expand               bool
		filterEvens          bool
		expectedTotalItems   int
		expectedOrderedItems []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

		// Push splits into input pipe
		var inSplits []flowz.Split[int]
		for _, batch := range s.inputSplits {
			inSplits = append(inSplits, flowz.NewSliceSplit(batch, true))
		}
		if len(inSplits) > 0 {
			_, err := pw.SendSplits(ctx, inSplits)
			require.NoError(t, err)
		}
		require.NoError(t, pw.Close())

		type StageState struct {
			beginCall atomic.Int32
			endCall   atomic.Int32
			deferCall atomic.Int32
		}

		var st *StageState
		var beginSplitCalls atomic.Int32
		var endSplitCalls atomic.Int32
		var deferSplitCalls atomic.Int32

		opts := Options[int, int, *StageState]{
			DefaultControl: Control{
				MaxConcurrency:       4,
				SplitsOrdered:        s.splitsOrdered,
				IgnoreSplitsOrdering: s.ignoreSplitsOrdering,
				ElementsOrdered:      true,
			},
			BeginTransform: func(ctx context.Context, in flowz.PipeInfo) (*StageState, Control, error) {
				st = &StageState{}
				st.beginCall.Add(1)
				return st, Control{}, nil
			},
			EndTransform: func(ctx context.Context, params PipeParams, state *StageState) error {
				state.endCall.Add(1)
				return nil
			},
			DeferTransform: func(ctx context.Context, params PipeParams, state *StageState) {
				state.deferCall.Add(1)
			},
			BeginSplit: func(ctx context.Context, params SplitParams, state *StageState) error {
				beginSplitCalls.Add(1)
				return nil
			},
			Transform: func(
				ctx context.Context,
				params SplitParams,
				state *StageState,
				consume flowz.Fetch[int],
				emit func(batch []int) error,
			) error {
				buf := make([]int, 256)
				for {
					n, err := consume(ctx, buf, len(buf))
					if n > 0 {
						if s.filterEvens {
							// Filter: only emit odd numbers (could emit 0 items)
							var odds []int
							for _, v := range buf[:n] {
								if v%2 != 0 {
									odds = append(odds, v*10)
								}
							}
							if len(odds) > 0 {
								if eErr := emit(odds); eErr != nil {
									return fmt.Errorf("emit odds: %w", eErr)
								}
							}
						} else if s.expand {
							// Expand 1 -> N: emit each item as its own split
							for _, v := range buf[:n] {
								if eErr := emit([]int{v * 10}); eErr != nil {
									return fmt.Errorf("emit expanded: %w", eErr)
								}
							}
						} else {
							// Standard 1 -> 1: multiply by 10 and emit
							out := make([]int, n)
							for i := 0; i < n; i++ {
								out[i] = buf[i] * 10
							}
							if eErr := emit(out); eErr != nil {
								return fmt.Errorf("emit: %w", eErr)
							}
						}
					}
					if err == io.EOF {
						break
					}
					if err != nil {
						return fmt.Errorf("consume: %w", err)
					}
				}
				return nil
			},
			EndSplit: func(ctx context.Context, params SplitParams, state *StageState) error {
				endSplitCalls.Add(1)
				return nil
			},
			DeferSplit: func(ctx context.Context, params SplitParams, state *StageState) {
				deferSplitCalls.Add(1)
			},
		}

		items, err := Collect(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 4})
		require.NoError(t, err)
		require.Equal(t, s.expectedTotalItems, len(items))
		require.Equal(t, int32(1), st.beginCall.Load())
		require.Equal(t, int32(1), st.endCall.Load())
		require.Equal(t, int32(1), st.deferCall.Load())
		require.Equal(t, len(s.inputSplits), int(beginSplitCalls.Load()))
		require.Equal(t, len(s.inputSplits), int(endSplitCalls.Load()))
		require.Equal(t, len(s.inputSplits), int(deferSplitCalls.Load()))

		if len(s.expectedOrderedItems) == 0 {
			require.Empty(t, items)
		} else if !s.ignoreSplitsOrdering {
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
			name:                 "Empty pipeline",
			inputSplits:          nil,
			splitsOrdered:        true,
			expectedTotalItems:   0,
			expectedOrderedItems: nil,
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:                 "Single split transform",
			inputSplits:          [][]int{{1, 2, 3, 4}},
			splitsOrdered:        true,
			expectedTotalItems:   4,
			expectedOrderedItems: []int{10, 20, 30, 40},
		})
	})

	t.Run("Scenario_MultiSplit_Ordered", func(t *testing.T) {
		check(t, testScenario{
			name:                 "Multi split ordered transform",
			inputSplits:          [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			splitsOrdered:        true,
			expectedTotalItems:   8,
			expectedOrderedItems: []int{10, 20, 30, 40, 50, 60, 70, 80},
		})
	})

	t.Run("Scenario_MultiSplit_Unordered", func(t *testing.T) {
		check(t, testScenario{
			name:                 "Multi split unordered transform",
			inputSplits:          [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			ignoreSplitsOrdering: true,
			expectedTotalItems:   8,
			expectedOrderedItems: []int{10, 20, 30, 40, 50, 60, 70, 80},
		})
	})

	t.Run("Scenario_OneToMany_Expand", func(t *testing.T) {
		check(t, testScenario{
			name:                 "One to many expand per item",
			inputSplits:          [][]int{{1, 2}, {3, 4}},
			splitsOrdered:        true,
			expand:               true,
			expectedTotalItems:   4,
			expectedOrderedItems: []int{10, 20, 30, 40},
		})
	})

	t.Run("Scenario_OneToZero_Filter", func(t *testing.T) {
		check(t, testScenario{
			name:                 "One to zero filter evens out",
			inputSplits:          [][]int{{2, 4}, {1, 3}, {6, 8}, {5, 7}},
			splitsOrdered:        true,
			filterEvens:          true,
			expectedTotalItems:   4,
			expectedOrderedItems: []int{10, 30, 50, 70},
		})
	})
}

func TestUnitTransformOrderingFlags(t *testing.T) {
	pw := flowz.NewPipe[int](flowz.BufferOptions{})

	optsDefault := Options[int, int, struct{}]{}
	tDefault, _ := New(pw.GetPipe(), optsDefault)
	require.True(t, tDefault.ShouldOrderSplits())
	require.True(t, tDefault.ShouldOrderElements())

	optsRelaxed := Options[int, int, struct{}]{
		DefaultControl: Control{
			IgnoreSplitsOrdering:   true,
			IgnoreElementsOrdering: true,
		},
	}
	tRelaxed, _ := New(pw.GetPipe(), optsRelaxed)
	require.False(t, tRelaxed.ShouldOrderSplits())
	require.False(t, tRelaxed.ShouldOrderElements())

	optsExplicitOrder := Options[int, int, struct{}]{
		DefaultControl: Control{
			SplitsOrdered:   true,
			ElementsOrdered: true,
		},
	}
	tExplicit, _ := New(pw.GetPipe(), optsExplicitOrder)
	require.True(t, tExplicit.ShouldOrderSplits())
	require.True(t, tExplicit.ShouldOrderElements())
}

func TestUnitTransformBackpressure(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

	opts := Options[int, int, struct{}]{
		DefaultControl: Control{
			MaxConcurrency:   2,
			MaxPendingSplits: 2,
		},
		Transform: func(ctx context.Context, params SplitParams, state struct{}, consume flowz.Fetch[int], emit func([]int) error) error {
			return nil
		},
	}

	trans, _ := New(pw.GetPipe(), opts)
	st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	trans.SetState(st)

	// Artificially populate pending splits to hit MaxPendingSplits ceiling
	func() {
		trans.mu.Lock()
		defer trans.mu.Unlock()
		trans.pending[1] = []flowz.Split[int]{}
		trans.pending[2] = []flowz.Split[int]{}
	}()

	// RoutineDemand should backpressure to 0
	require.Equal(t, 0, trans.RoutineDemand(ctx), "expected backpressure to halt RoutineDemand when pending limit reached")

	// Clear pending splits
	func() {
		trans.mu.Lock()
		defer trans.mu.Unlock()
		delete(trans.pending, 1)
		delete(trans.pending, 2)
	}()

	// Push a split into input pipe so splits are ready
	sp := flowz.NewSliceSplit([]int{1, 2}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
	require.NoError(t, err)

	require.True(t, trans.RoutineDemand(ctx) > 0, "demand should become positive once pending is cleared and split is available")

	// Simulate output writer full
	pwOutFull := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1, MaxBytes: 1})
	// Fill the buffer to capacity
	_, err = pwOutFull.SendSplits(ctx, []flowz.Split[int]{flowz.NewSliceSplit([]int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, true)})
	require.NoError(t, err)
	trans.writer = pwOutFull

	require.Equal(t, 0, trans.RoutineDemand(ctx), "expected demand to be 0 when downstream output pipe is full")
}

func TestUnitTransformConcurrencyScaling(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

	// Send 10 splits into the pipe
	var splits []flowz.Split[int]
	for i := 0; i < 10; i++ {
		splits = append(splits, flowz.NewSliceSplit([]int{i}, true))
	}
	_, err := pw.SendSplits(ctx, splits)
	require.NoError(t, err)

	// A. Unconstrained: MaxConcurrency = 0 (or unspecified)
	tUnconstrained, _ := New(pw.GetPipe(), Options[int, int, struct{}]{})
	st1 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	tUnconstrained.SetState(st1)
	require.Equal(t, 10, tUnconstrained.RoutineDemand(ctx), "unconstrained transform should demand all 10 ready splits")

	// B. Constrained: MaxConcurrency = 3
	tConstrained, _ := New(pw.GetPipe(), Options[int, int, struct{}]{
		DefaultControl: Control{
			MaxConcurrency: 3,
		},
	})
	st2 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	tConstrained.SetState(st2)
	require.Equal(t, 3, tConstrained.RoutineDemand(ctx), "constrained transform should cap demand at MaxConcurrency")
}

func TestUnitTransformErrors(t *testing.T) {
	type testScenario struct {
		name          string
		hookToFail    string
		expectedError string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

		sp := flowz.NewSliceSplit([]int{1, 2, 3}, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		require.NoError(t, pw.Close())

		opts := Options[int, int, *int]{
			BeginTransform: func(ctx context.Context, in flowz.PipeInfo) (*int, Control, error) {
				if s.hookToFail == "BeginTransform" {
					return nil, Control{}, fmt.Errorf("injected BeginTransform err")
				}
				return new(int), Control{}, nil
			},
			BeginSplit: func(ctx context.Context, params SplitParams, state *int) error {
				if s.hookToFail == "BeginSplit" {
					return fmt.Errorf("injected BeginSplit err")
				}
				return nil
			},
			Transform: func(ctx context.Context, params SplitParams, state *int, consume flowz.Fetch[int], emit func([]int) error) error {
				if s.hookToFail == "Transform" {
					return fmt.Errorf("injected Transform err")
				}
				buf := make([]int, 10)
				n, _ := consume(ctx, buf, len(buf))
				if n > 0 {
					_ = emit(buf[:n])
				}
				return nil
			},
			EndSplit: func(ctx context.Context, params SplitParams, state *int) error {
				if s.hookToFail == "EndSplit" {
					return fmt.Errorf("injected EndSplit err")
				}
				return nil
			},
			EndTransform: func(ctx context.Context, params PipeParams, state *int) error {
				if s.hookToFail == "EndTransform" {
					return fmt.Errorf("injected EndTransform err")
				}
				return nil
			},
		}

		_, runErr := Collect(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 1})
		require.Error(t, runErr)
		require.Contains(t, runErr.Error(), s.expectedError)
	}

	t.Run("Scenario_BeginTransformErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "BeginTransform failure",
			hookToFail:    "BeginTransform",
			expectedError: "injected BeginTransform err",
		})
	})

	t.Run("Scenario_BeginSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "BeginSplit failure",
			hookToFail:    "BeginSplit",
			expectedError: "injected BeginSplit err",
		})
	})

	t.Run("Scenario_TransformErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "Transform failure",
			hookToFail:    "Transform",
			expectedError: "injected Transform err",
		})
	})

	t.Run("Scenario_EndSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "EndSplit failure",
			hookToFail:    "EndSplit",
			expectedError: "injected EndSplit err",
		})
	})

	t.Run("Scenario_EndTransformErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "EndTransform failure",
			hookToFail:    "EndTransform",
			expectedError: "injected EndTransform err",
		})
	})
}

func TestUnitTransformStateless(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pw := flowz.NewPipe[string](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
	sp := flowz.NewSliceSplit([]string{"hello", "world"}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[string]{sp})
	require.NoError(t, err)
	require.NoError(t, pw.Close())

	// Notice: No BeginTransform, EndTransform, or State needed!
	opts := Options[string, int, struct{}]{
		Transform: func(ctx context.Context, params SplitParams, _ struct{}, consume flowz.Fetch[string], emit func([]int) error) error {
			buf := make([]string, 16)
			for {
				n, cErr := consume(ctx, buf, len(buf))
				if n > 0 {
					out := make([]int, n)
					for i := 0; i < n; i++ {
						out[i] = len(buf[i])
					}
					if eErr := emit(out); eErr != nil {
						return fmt.Errorf("emit lengths: %w", eErr)
					}
				}
				if cErr == io.EOF {
					break
				}
				if cErr != nil {
					return fmt.Errorf("consume strings: %w", cErr)
				}
			}
			return nil
		},
	}

	items, err := Collect(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 2})
	require.NoError(t, err)
	require.Equal(t, []int{5, 5}, items)
}

func TestUnitTransformDiscard(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
	sp := flowz.NewSliceSplit([]int{1, 2, 3, 4, 5, 6}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
	require.NoError(t, err)
	require.NoError(t, pw.Close())

	opts := Options[int, int, struct{}]{
		Transform: func(ctx context.Context, params SplitParams, _ struct{}, consume flowz.Fetch[int], emit func([]int) error) error {
			// Discard first 2 items (1, 2)
			d, dErr := consume(ctx, nil, 2)
			require.NoError(t, dErr)
			require.Equal(t, 2, d)

			// Read remaining items
			buf := make([]int, 10)
			n, rErr := consume(ctx, buf, len(buf))
			require.NoError(t, rErr)
			out := make([]int, n)
			for i := 0; i < n; i++ {
				out[i] = buf[i] * 10
			}
			return emit(out)
		},
	}

	items, err := Collect(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Equal(t, []int{30, 40, 50, 60}, items)
}
