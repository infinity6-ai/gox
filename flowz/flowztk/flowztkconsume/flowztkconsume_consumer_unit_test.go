package flowztkconsume

import (
	"context"
	"fmt"
	"io"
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
		name          string
		inputSplits   [][]int
		expectedSum   int
		expectedCount int
		expectedCalls int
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

		// We will test an inline MapReduce that computes Sum, Count, and tracks hook calls.
		type Result struct {
			Sum          int
			Count        int
			BeginResCall int
			FinResCall   int
		}

		type Acc struct {
			Sum          int
			Count        int
			BeginSlcCall int
			FinSlcCall   int
		}

		var globalReduceCalls atomic.Int32

		opts := Options[int, *Acc, *Result]{
			MaxConcurrency: 4,
			BeginResult: func(ctx context.Context) (*Result, error) {
				return &Result{BeginResCall: 1}, nil
			},
			BeginSlice: func(ctx context.Context) (*Acc, error) {
				return &Acc{BeginSlcCall: 1}, nil
			},
			Consume: func(ctx context.Context, acc *Acc, read func([]int) (int, error)) error {
				buf := make([]int, 256)
				for {
					n, err := read(buf)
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
			FinalizeSlice: func(ctx context.Context, acc *Acc) error {
				acc.FinSlcCall = 1
				return nil
			},
			Reduce: func(ctx context.Context, result *Result, accs []*Acc) error {
				globalReduceCalls.Add(1)
				for _, a := range accs {
					require.Equal(t, 1, a.BeginSlcCall)
					require.Equal(t, 1, a.FinSlcCall)
					result.Sum += a.Sum
					result.Count += a.Count
				}
				return nil
			},
			FinalizeResult: func(ctx context.Context, result *Result) error {
				result.FinResCall = 1
				return nil
			},
		}

		res, err := Consume(ctx, pw.Pipe(), opts, scheduler.Options{MaxRoutines: 4})
		require.NoError(t, err)

		require.Equal(t, 1, res.BeginResCall, "BeginResult should be called exactly once")
		require.Equal(t, 1, res.FinResCall, "FinalizeResult should be called exactly once")
		require.Equal(t, s.expectedSum, res.Sum)
		require.Equal(t, s.expectedCount, res.Count)
		require.Equal(t, int32(s.expectedCalls), globalReduceCalls.Load(), "Reduce calls did not match expected")
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "empty stream triggers lifecycle but no reduction",
			inputSplits:   nil,
			expectedSum:   0,
			expectedCount: 0,
			expectedCalls: 0,
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:          "single split maps and reduces properly",
			inputSplits:   [][]int{{1, 2, 3, 4, 5}},
			expectedSum:   15,
			expectedCount: 5,
			expectedCalls: 1, // One split = one reduce call
		})
	})

	t.Run("Scenario_MultiSplit", func(t *testing.T) {
		check(t, testScenario{
			name:          "multiple splits concurrently reduced",
			inputSplits:   [][]int{{1, 2}, {3, 4}, {5, 6}, {7, 8}},
			expectedSum:   36,
			expectedCount: 8,
			expectedCalls: 4, // In a perfectly isolated test without blocking, they might arrive separately, so up to 4 calls.
		})
	})
}

func TestUnitConsumer_Errors(t *testing.T) {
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
			BeginResult: func(ctx context.Context) (*int, error) {
				if s.hookToFail == "BeginResult" {
					return nil, fmt.Errorf("injected BeginResult err")
				}
				return new(int), nil
			},
			BeginSlice: func(ctx context.Context) (*int, error) {
				if s.hookToFail == "BeginSlice" {
					return nil, fmt.Errorf("injected BeginSlice err")
				}
				return new(int), nil
			},
			Consume: func(ctx context.Context, acc *int, read func([]int) (int, error)) error {
				if s.hookToFail == "Consume" {
					return fmt.Errorf("injected Consume err")
				}
				// Drain the split so it completes
				buf := make([]int, 256)
				for {
					if _, err := read(buf); err == io.EOF {
						break
					} else if err != nil {
						return err
					}
				}
				return nil
			},
			FinalizeSlice: func(ctx context.Context, acc *int) error {
				if s.hookToFail == "FinalizeSlice" {
					return fmt.Errorf("injected FinalizeSlice err")
				}
				return nil
			},
			Reduce: func(ctx context.Context, result *int, accs []*int) error {
				if s.hookToFail == "Reduce" {
					return fmt.Errorf("injected Reduce err")
				}
				return nil
			},
			FinalizeResult: func(ctx context.Context, result *int) error {
				if s.hookToFail == "FinalizeResult" {
					return fmt.Errorf("injected FinalizeResult err")
				}
				return nil
			},
		}

		_, err = Consume(ctx, pw.Pipe(), opts, scheduler.Options{MaxRoutines: 1})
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

	t.Run("Scenario_BeginSliceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on BeginSlice",
			hookToFail:    "BeginSlice",
			expectedError: "injected BeginSlice err",
		})
	})

	t.Run("Scenario_ConsumeErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on Consume",
			hookToFail:    "Consume",
			expectedError: "injected Consume err",
		})
	})

	t.Run("Scenario_FinalizeSliceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on FinalizeSlice",
			hookToFail:    "FinalizeSlice",
			expectedError: "injected FinalizeSlice err",
		})
	})

	t.Run("Scenario_ReduceErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on Reduce",
			hookToFail:    "Reduce",
			expectedError: "injected Reduce err",
		})
	})

	t.Run("Scenario_FinalizeResultErr", func(t *testing.T) {
		check(t, testScenario{
			name:          "fail on FinalizeResult",
			hookToFail:    "FinalizeResult",
			expectedError: "injected FinalizeResult err",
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
		BeginResult: func(ctx context.Context) (*int, error) { return new(int), nil },
		BeginSlice:  func(ctx context.Context) (*int, error) { return new(int), nil },
		Consume: func(ctx context.Context, acc *int, read func([]int) (int, error)) error {
			buf := make([]int, 10)
			for {
				n, err := read(buf)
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
		Reduce: func(ctx context.Context, result *int, accs []*int) error {
			for _, a := range accs {
				*result += *a
			}
			return nil
		},
	}

	c := New(pw.Pipe(), opts)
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
