package flowztkchan_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkchan"

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitToChanTask(t *testing.T) {
	type testScenario struct {
		name     string
		input    []string
		expected []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[string](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		if len(s.input) > 0 {
			sp := flowz.NewSliceSplit(s.input, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[string]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		outCh := make(chan string, 100)
		task := NewToChanTask(pw.GetPipe(), outCh, ToOptions{MaxConcurrency: 2})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(task)

		err := sched.Run(ctx)
		require.NoError(t, err)

		var results []string
		for item := range outCh {
			results = append(results, item)
		}

		require.Equal(t, s.expected, results)
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty pipe to channel",
			input:    nil,
			expected: nil,
		})
	})

	t.Run("Scenario_Stream_Items", func(t *testing.T) {
		check(t, testScenario{
			name:     "stream items through channel",
			input:    []string{"alpha", "bravo", "charlie"},
			expected: []string{"alpha", "bravo", "charlie"},
		})
	})
}

func TestUnitToChanLifecycle(t *testing.T) {
	type testScenario struct {
		name     string
		items    []int
		keepOpen bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit(s.items, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		ch := make(chan int, len(s.items)+1)
		toTask := ToChan(pw.GetPipe(), ch, ToOptions{
			KeepOpen: s.keepOpen,
		})

		require.True(t, toTask.RoutineDemand(ctx) > 0)

		// Run task synchronously
		err = toTask.Run(ctx)
		require.NoError(t, err)

		var received []int
		if !s.keepOpen {
			for v := range ch {
				received = append(received, v)
			}
		} else {
			for len(ch) > 0 {
				received = append(received, <-ch)
			}
			select {
			case ch <- 999:
				require.Equal(t, 999, <-ch)
			default:
				t.Fatal("channel should have been open and writable")
			}
		}

		require.Equal(t, s.items, received)
	}

	t.Run("Scenario_Close_On_EOF", func(t *testing.T) {
		check(t, testScenario{
			name:     "drains pipe to channel and closes channel on EOF",
			items:    []int{10, 20, 30, 40, 50},
			keepOpen: false,
		})
	})

	t.Run("Scenario_KeepOpen", func(t *testing.T) {
		check(t, testScenario{
			name:     "keepOpen leaves channel open for subsequent sends",
			items:    []int{1, 2, 3},
			keepOpen: true,
		})
	})
}

func TestUnitToChanSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name       string
		itemCount  int
		concurGrid flowz.Concurrency
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := 0; i < s.itemCount; i++ {
			items[i] = i * 2
		}

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit(items, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		outCh := make(chan int, s.itemCount)
		toTask := ToChan(pw.GetPipe(), outCh, ToOptions{
			MaxConcurrency: s.concurGrid,
		})

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: int(s.concurGrid),
		})
		sched.Register(toTask)

		err = sched.Run(ctx)
		require.NoError(t, err)

		var results []int
		for v := range outCh {
			results = append(results, v)
		}

		require.ElementsMatch(t, items, results)
		require.Equal(t, s.itemCount, len(results))
	}

	t.Run("Scenario_Scheduler_Parallel", func(t *testing.T) {
		check(t, testScenario{
			name:       "items streamed to channel via scheduler",
			itemCount:  100,
			concurGrid: 4,
		})
	})

	t.Run("Scenario_Scheduler_SingleThread", func(t *testing.T) {
		check(t, testScenario{
			name:       "single-threaded cooperative execution",
			itemCount:  50,
			concurGrid: 1,
		})
	})
}
