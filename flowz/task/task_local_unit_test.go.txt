package task_test

import . "github.com/infinity6-ai/gox/flowz/task"

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/infinity6-ai/gox/commonz/errorz/must"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mustenvelop"
	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/stretchr/testify/require"
)

type mockObserver struct {
	observer.NoopObserver
	mu        sync.Mutex
	loggedErr error
}

func (m *mockObserver) OnLog(ctx context.Context, entry observer.LogEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loggedErr = entry.Err
}

func TestUnitLocalTaskRoutineDemand(t *testing.T) {
	type testScenario struct {
		name           string
		splitsToSend   int
		maxConcurrency flowz.Concurrency
		expectedDemand int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		writer := flowz.NewPipe[int](flowz.BufferOptions{MaxBytes: 1024 * 1024})
		reader := writer.GetPipe()

		var splits []flowz.Split[int]
		for i := 0; i < s.splitsToSend; i++ {
			splits = append(splits, flowz.NewSliceSplit([]int{i}, true))
		}
		_, err := writer.SendSplits(ctx, splits)
		require.NoError(t, err)

		localTask := NewLocalTask(reader, func(ctx context.Context, split flowz.Split[int]) error {
			return nil
		}, LocalTaskOptions{
			MaxConcurrency: s.maxConcurrency,
		})

		require.Equal(t, s.expectedDemand, localTask.RoutineDemand(ctx))
	}

	t.Run("demand_capped_by_ready_splits_and_max_concurrency", func(t *testing.T) {
		check(t, testScenario{
			name:           "10 splits ready, maxConcurrency unconstrained (0) -> demand 10",
			splitsToSend:   10,
			maxConcurrency: 0,
			expectedDemand: 10,
		})
		check(t, testScenario{
			name:           "10 splits ready, maxConcurrency 4 -> demand 4",
			splitsToSend:   10,
			maxConcurrency: 4,
			expectedDemand: 4,
		})
		check(t, testScenario{
			name:           "2 splits ready, maxConcurrency 8 -> demand 2",
			splitsToSend:   2,
			maxConcurrency: 8,
			expectedDemand: 2,
		})
		check(t, testScenario{
			name:           "0 splits ready -> demand 0",
			splitsToSend:   0,
			maxConcurrency: 8,
			expectedDemand: 0,
		})
	})
}

func TestUnitLocalTaskExecutionAndDrain(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		writer := flowz.NewPipe[int](flowz.BufferOptions{MaxBytes: 1024 * 1024})
		reader := writer.GetPipe()

		split := flowz.NewSliceSplit([]int{1, 2, 3}, true)
		_, err := writer.SendSplits(ctx, []flowz.Split[int]{split})
		require.NoError(t, err)
		require.NoError(t, writer.Close())

		var processedItems []int
		localTask := NewLocalTask(reader, func(ctx context.Context, s flowz.Split[int]) error {
			buf := make([]int, 10)
			n, rErr := s.Read(ctx, buf, len(buf))
			if n > 0 {
				processedItems = append(processedItems, buf[:n]...)
			}
			return rErr
		}, LocalTaskOptions{MaxConcurrency: 2})

		// RunOne processes the available split
		err = localTask.RunOne(ctx)
		require.NoError(t, err)
		require.Equal(t, []int{1, 2, 3}, processedItems)

		// Next RunOne finds closed and empty pipe -> returns io.EOF
		err = localTask.RunOne(ctx)
		require.ErrorIs(t, err, io.EOF)
	}

	t.Run("processes_splits_and_returns_eof_when_drained", func(t *testing.T) {
		check(t, testScenario{
			name: "LocalTask normal execution lifecycle",
		})
	})
}

func TestUnitLocalTaskPanicBarrier(t *testing.T) {
	type testScenario struct {
		name          string
		panicVal      any
		expectedCause string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		writer := flowz.NewPipe[int](flowz.BufferOptions{MaxBytes: 1024})
		reader := writer.GetPipe()

		split := flowz.NewSliceSplit([]int{10}, true)
		_, err := writer.SendSplits(ctx, []flowz.Split[int]{split})
		require.NoError(t, err)

		obs := &mockObserver{}
		stage := observer.StageInfo{ID: "stage_crash"}

		localTask := NewLocalTask(reader, func(ctx context.Context, sp flowz.Split[int]) error {
			if sErr, ok := s.panicVal.(error); ok {
				must.Check(sErr)
			}
			panic(s.panicVal)
		}, LocalTaskOptions{
			MaxConcurrency: 1,
			Observer:       obs,
			Stage:          stage,
		})

		// Must recover cleanly without crashing the process
		err = localTask.RunOne(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.expectedCause)

		// Verify error was enveloped with stage info
		var envErr *mustenvelop.EnvelopedError
		require.True(t, errors.As(err, &envErr))
		require.Equal(t, "stage_crash", envErr.Stage.ID)

		// Verify observer received log notification
		logged := func() error {
			obs.mu.Lock()
			defer obs.mu.Unlock()
			return obs.loggedErr
		}()
		require.NotNil(t, logged)
		require.Contains(t, logged.Error(), s.expectedCause)
	}

	t.Run("recovers_from_error_panic", func(t *testing.T) {
		check(t, testScenario{
			name:          "Panic with structured error",
			panicVal:      errors.New("simulated split disaster"),
			expectedCause: "simulated split disaster",
		})
	})

	t.Run("recovers_from_string_panic", func(t *testing.T) {
		check(t, testScenario{
			name:          "Panic with raw string",
			panicVal:      "nil pointer dereference",
			expectedCause: "nil pointer dereference",
		})
	})
}
