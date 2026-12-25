package flowztkconsume

import (
	"context"
	"fmt"
	"io"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mockstate"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitConsumer(t *testing.T) {
	type testScenario struct {
		name                 string
		inputSplits          [][]int
		ignoreSplitsOrdering bool
		expectedSum          int
		expectedCount        int
		expectedSplitSums    []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

		// Push splits into the pipe
		var splits []flowz.Split[int]
		for _, batch := range s.inputSplits {
			splits = append(splits, flowz.NewSliceSplit(batch, true))
		}
		if len(splits) > 0 {
			_, err := pw.SendSplits(ctx, splits)
			require.NoError(t, err)
		}
		require.NoError(t, pw.Close())

		// Inline MapReduce computing Sum, Count, and tracking hook calls.
		type Result struct {
			Sum          int
			Count        int
			BeginResCall int
			EndResCall   int
			DeferResCall int
		}

		type Acc struct {
			Sum            int
			Count          int
			BeginSplitCall int
			EndSplitCall   int
			DeferSplitCall int
		}

		var globalSplitsReduced atomic.Int32
		var globalSplitsDeferred atomic.Int32
		var mu sync.Mutex
		var reducedSplitSums []int

		opts := Options[int, *Acc, *Result]{
			DefaultControl: Control{
				MaxConcurrency:       4,
				IgnoreSplitsOrdering: s.ignoreSplitsOrdering,
			},
			BeginResult: func(ctx context.Context, pipe flowz.PipeInfo) (*Result, Control, error) {
				return &Result{BeginResCall: 1}, Control{}, nil
			},
			EndResult: func(ctx context.Context, params PipeParams, result *Result) error {
				result.EndResCall = 1
				return nil
			},
			DeferResult: func(ctx context.Context, params PipeParams, result *Result) {
				result.DeferResCall = 1
			},
			BeginSplit: func(ctx context.Context, params SplitParams) (*Acc, error) {
				return &Acc{BeginSplitCall: 1}, nil
			},
			Consume: func(ctx context.Context, params SplitParams, acc *Acc, read flowz.Fetch[int]) error {
				buf := make([]int, 256)
				for {
					n, err := read(ctx, buf, len(buf))
					for _, v := range buf[:n] {
						acc.Sum += v
						acc.Count++
					}
					if err == io.EOF {
						break
					}
					if err != nil {
						return fmt.Errorf("read: %w", err)
					}
				}
				return nil
			},
			EndSplit: func(ctx context.Context, params SplitParams, acc *Acc) error {
				acc.EndSplitCall = 1
				return nil
			},
			DeferSplit: func(ctx context.Context, params SplitParams, acc *Acc) {
				acc.DeferSplitCall = 1
				globalSplitsDeferred.Add(1)
			},
			Reduce: func(ctx context.Context, params PipeParams, result *Result, accs []*Acc) error {
				mu.Lock()
				defer mu.Unlock()
				globalSplitsReduced.Add(int32(len(accs)))
				for _, a := range accs {
					require.Equal(t, 1, a.BeginSplitCall)
					require.Equal(t, 1, a.EndSplitCall)
					result.Sum += a.Sum
					result.Count += a.Count
					reducedSplitSums = append(reducedSplitSums, a.Sum)
				}
				return nil
			},
		}

		res, err := Consume(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 4})
		require.NoError(t, err)

		require.Equal(t, 1, res.BeginResCall, "BeginResult should be called exactly once")
		require.Equal(t, 1, res.EndResCall, "EndResult should be called exactly once")
		require.Equal(t, 1, res.DeferResCall, "DeferResult should be called exactly once")
		require.Equal(t, s.expectedSum, res.Sum)
		require.Equal(t, s.expectedCount, res.Count)
		require.Equal(t, len(s.inputSplits), int(globalSplitsReduced.Load()), "Total reduced splits did not match expected")
		require.Equal(t, len(s.inputSplits), int(globalSplitsDeferred.Load()), "Total deferred splits did not match expected")

		if s.expectedSplitSums != nil {
			mu.Lock()
			defer mu.Unlock()
			if s.ignoreSplitsOrdering {
				// In unordered mode, elements may arrive in any order, but all must be present
				gotSorted := make([]int, len(reducedSplitSums))
				copy(gotSorted, reducedSplitSums)
				sort.Ints(gotSorted)
				expSorted := make([]int, len(s.expectedSplitSums))
				copy(expSorted, s.expectedSplitSums)
				sort.Ints(expSorted)
				require.Equal(t, expSorted, gotSorted)
			} else {
				// In ordered mode, sequence order must be strictly preserved
				require.Equal(t, s.expectedSplitSums, reducedSplitSums)
			}
		}
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:              "empty stream triggers lifecycle but no reduction",
			inputSplits:       nil,
			expectedSum:       0,
			expectedCount:     0,
			expectedSplitSums: nil,
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:              "single split maps and reduces properly",
			inputSplits:       [][]int{{1, 2, 3, 4, 5}},
			expectedSum:       15,
			expectedCount:     5,
			expectedSplitSums: []int{15},
		})
	})

	t.Run("Scenario_MultiSplit_Ordered", func(t *testing.T) {
		check(t, testScenario{
			name:              "multiple splits concurrently reduced in strict sequence order",
			inputSplits:       [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			expectedSum:       36,
			expectedCount:     8,
			expectedSplitSums: []int{3, 7, 11, 15}, // 1+2=3, 3+4=7, 5+6=11, 7+8=15 in exact order
		})
	})

	t.Run("Scenario_MultiSplit_Unordered", func(t *testing.T) {
		check(t, testScenario{
			name:                 "multiple splits reduced immediately out-of-order",
			inputSplits:          [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			ignoreSplitsOrdering: true,
			expectedSum:          36,
			expectedCount:        8,
			expectedSplitSums:    []int{3, 7, 11, 15},
		})
	})
}

func TestUnitConsumerOrderingFlags(t *testing.T) {
	pw := flowz.NewPipe[int](flowz.BufferOptions{})

	optsDefault := Options[int, *int, *int]{}
	cDefault := New(pw.GetPipe(), optsDefault)
	require.True(t, cDefault.ShouldOrderSplits())
	require.True(t, cDefault.ShouldOrderElements())

	optsRelaxed := Options[int, *int, *int]{
		DefaultControl: Control{
			IgnoreSplitsOrdering:   true,
			IgnoreElementsOrdering: true,
		},
	}
	cRelaxed := New(pw.GetPipe(), optsRelaxed)
	require.False(t, cRelaxed.ShouldOrderSplits())
	require.False(t, cRelaxed.ShouldOrderElements())
}

func TestUnitConsumerBackpressure(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

	opts := Options[int, *int, *int]{
		DefaultControl: Control{
			MaxConcurrency:   2,
			MaxPendingSplits: 2,
		},
		BeginResult: func(ctx context.Context, pipe flowz.PipeInfo) (*int, Control, error) { return new(int), Control{}, nil },
		BeginSplit:  func(ctx context.Context, params SplitParams) (*int, error) { return new(int), nil },
		Consume:     func(ctx context.Context, params SplitParams, acc *int, read flowz.Fetch[int]) error { return nil },
		Reduce:      func(ctx context.Context, params PipeParams, result *int, splits []*int) error { return nil },
	}

	c := New(pw.GetPipe(), opts)
	st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	c.SetState(st)

	// Artificially populate pending splits to hit MaxPendingSplits ceiling
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.pending[1] = new(int)
		c.pending[2] = new(int)
	}()

	// RoutineDemand should backpressure to 0
	require.Equal(t, 0, c.RoutineDemand(ctx), "expected backpressure to halt RoutineDemand when pending limit reached")

	// Clear pending splits
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.pending, 1)
		delete(c.pending, 2)
	}()

	// With an empty pipe and GetSplitTotal not at EOF, RoutineDemand returns 0 splits available
	// But let's add a split and verify demand is positive
	sp := flowz.NewSliceSplit([]int{1, 2}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
	require.NoError(t, err)

	require.True(t, c.RoutineDemand(ctx) > 0, "demand should become positive once pending is cleared and split is available")
}

func TestUnitConsumerConcurrencyScaling(t *testing.T) {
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
	cUnconstrained := New(pw.GetPipe(), Options[int, *int, *int]{})
	st1 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	cUnconstrained.SetState(st1)
	require.Equal(t, 10, cUnconstrained.RoutineDemand(ctx), "unconstrained consumer should demand all 10 ready splits")

	// B. Constrained: MaxConcurrency = 3
	cConstrained := New(pw.GetPipe(), Options[int, *int, *int]{
		DefaultControl: Control{
			MaxConcurrency: 3,
		},
	})
	st2 := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	cConstrained.SetState(st2)
	require.Equal(t, 3, cConstrained.RoutineDemand(ctx), "constrained consumer should cap demand at MaxConcurrency")
}

func TestUnitConsumerErrors(t *testing.T) {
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

		opts := Options[int, *int, *int]{
			BeginResult: func(ctx context.Context, pipe flowz.PipeInfo) (*int, Control, error) {
				if s.hookToFail == "BeginResult" {
					return nil, Control{}, fmt.Errorf("injected BeginResult err")
				}
				return new(int), Control{}, nil
			},
			BeginSplit: func(ctx context.Context, params SplitParams) (*int, error) {
				if s.hookToFail == "BeginSplit" {
					return nil, fmt.Errorf("injected BeginSplit err")
				}
				return new(int), nil
			},
			Consume: func(ctx context.Context, params SplitParams, acc *int, read flowz.Fetch[int]) error {
				if s.hookToFail == "Consume" {
					return fmt.Errorf("injected Consume err")
				}
				buf := make([]int, 256)
				for {
					if _, err := read(ctx, buf, len(buf)); err == io.EOF {
						break
					} else if err != nil {
						return err
					}
				}
				return nil
			},
			EndSplit: func(ctx context.Context, params SplitParams, acc *int) error {
				if s.hookToFail == "EndSplit" {
					return fmt.Errorf("injected EndSplit err")
				}
				return nil
			},
			DeferSplit: func(ctx context.Context, params SplitParams, acc *int) {
			},
			Reduce: func(ctx context.Context, params PipeParams, result *int, accs []*int) error {
				if s.hookToFail == "Reduce" {
					return fmt.Errorf("injected Reduce err")
				}
				return nil
			},
			EndResult: func(ctx context.Context, params PipeParams, result *int) error {
				if s.hookToFail == "EndResult" {
					return fmt.Errorf("injected EndResult err")
				}
				return nil
			},
			DeferResult: func(ctx context.Context, params PipeParams, result *int) {
			},
		}

		_, err = Consume(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 1})
		require.Error(t, err)
		require.Contains(t, err.Error(), s.expectedError)
	}

	t.Run("Scenario_BeginResultErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on BeginResult",
			hookToFail:    "BeginResult",
			expectedError: "injected BeginResult err",
		})
	})

	t.Run("Scenario_BeginSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on BeginSplit",
			hookToFail:    "BeginSplit",
			expectedError: "injected BeginSplit err",
		})
	})

	t.Run("Scenario_ConsumeErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on Consume",
			hookToFail:    "Consume",
			expectedError: "injected Consume err",
		})
	})

	t.Run("Scenario_EndSplitErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on EndSplit",
			hookToFail:    "EndSplit",
			expectedError: "injected EndSplit err",
		})
	})

	t.Run("Scenario_ReduceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on Reduce",
			hookToFail:    "Reduce",
			expectedError: "injected Reduce err",
		})
	})

	t.Run("Scenario_EndResultErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on EndResult",
			hookToFail:    "EndResult",
			expectedError: "injected EndResult err",
		})
	})
}

func TestUnitConsumerLifecycleManual(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
	sp := flowz.NewSliceSplit([]int{1, 2, 3}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
	require.NoError(t, err)
	require.NoError(t, pw.Close())

	opts := Options[int, *int, *int]{
		BeginResult: func(ctx context.Context, pipe flowz.PipeInfo) (*int, Control, error) { return new(int), Control{}, nil },
		BeginSplit:  func(ctx context.Context, params SplitParams) (*int, error) { return new(int), nil },
		Consume: func(ctx context.Context, params SplitParams, acc *int, read flowz.Fetch[int]) error {
			buf := make([]int, 10)
			for {
				n, err := read(ctx, buf, len(buf))
				for _, v := range buf[:n] {
					*acc += v
				}
				if err == io.EOF {
					break
				}
				if err != nil {
					return err
				}
			}
			return nil
		},
		Reduce: func(ctx context.Context, params PipeParams, result *int, accs []*int) error {
			for _, a := range accs {
				*result += *a
			}
			return nil
		},
	}

	c := New(pw.GetPipe(), opts)
	st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
	c.SetState(st)

	require.True(t, c.RoutineDemand(ctx) > 0)

	// Since we are not using the scheduler, we manually emulate its loop
	require.NoError(t, c.RunBegin(ctx))

	for {
		err := c.RunOne(ctx)
		if err == io.EOF {
			st.SetStatus(task.StatusFinalized)
			break
		}
		require.NoError(t, err)
	}

	require.NoError(t, c.RunFinalize(ctx))
	require.Equal(t, 6, *c.Result())
	require.Equal(t, 0, c.RoutineDemand(ctx))
}

func TestUnitConsumerDiscard(t *testing.T) {
	ctx := context.Background()
	pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})

	// Send split with [10, 20, 30, 40, 50]
	sp := flowz.NewSliceSplit([]int{10, 20, 30, 40, 50}, true)
	_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
	require.NoError(t, err)
	require.NoError(t, pw.Close())

	opts := Options[int, *int, *int]{
		BeginResult: func(ctx context.Context, pipe flowz.PipeInfo) (*int, Control, error) { return new(int), Control{}, nil },
		BeginSplit:  func(ctx context.Context, params SplitParams) (*int, error) { return new(int), nil },
		Consume: func(ctx context.Context, params SplitParams, acc *int, read flowz.Fetch[int]) error {
			// Discard first 2 items (10, 20)
			d, dErr := read(ctx, nil, 2)
			require.NoError(t, dErr)
			require.Equal(t, 2, d)

			// Read remaining items (30, 40, 50)
			buf := make([]int, 10)
			n, rErr := read(ctx, buf, len(buf))
			require.NoError(t, rErr)
			for _, v := range buf[:n] {
				*acc += v
			}
			return nil
		},
		Reduce: func(ctx context.Context, params PipeParams, result *int, splits []*int) error {
			for _, s := range splits {
				*result += *s
			}
			return nil
		},
	}

	res, err := Consume(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Equal(t, 120, *res) // 30 + 40 + 50 = 120
}
