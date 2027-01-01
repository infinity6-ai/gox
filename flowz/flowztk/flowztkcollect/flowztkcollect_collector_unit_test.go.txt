package flowztkcollect_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/mockstate"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitCollector(t *testing.T) {
	type testScenario struct {
		name     string
		input    []int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		if len(s.input) > 0 {
			sp := flowz.NewSliceSplit(s.input, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		results, err := Collect(ctx, pw.GetPipe(), scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)

		require.Equal(t, s.expected, results)
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty collection",
			input:    nil,
			expected: []int{},
		})
	})

	t.Run("Scenario_Items_Ordering", func(t *testing.T) {
		check(t, testScenario{
			name:     "collect preserve FIFO sequence across splits",
			input:    []int{1, 2, 3, 4, 5, 6, 7, 8},
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8},
		})
	})
}

func TestUnitCollectorLifecycle(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i * 2
		}

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit(items, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		collector := New(pw.GetPipe())
		st := mockstate.New(mockstate.Options{Status: task.StatusRunning})
		collector.SetState(st)

		require.True(t, collector.RoutineDemand(ctx) > 0)

		// Drain using RunOne
		for {
			rErr := collector.RunOne(ctx)
			if rErr == io.EOF {
				st.SetStatus(task.StatusFinalized)
				break
			}
			require.NoError(t, rErr)
		}

		collected := collector.Items()
		require.Equal(t, items, collected)
		require.Equal(t, 0, collector.RoutineDemand(ctx))
	}

	t.Run("Scenario_Lifecycle", func(t *testing.T) {
		check(t, testScenario{
			name:      "50 items lifecycle drain",
			itemCount: 50,
		})
	})
}

func TestUnitCollectorConcurrent(t *testing.T) {
	type testScenario struct {
		name       string
		itemCount  int
		goroutines int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i + 1
		}

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit(items, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		collector := New(pw.GetPipe())
		collector.SetState(mockstate.New(mockstate.Options{Status: task.StatusRunning}))

		var wg sync.WaitGroup
		for i := 0; i < s.goroutines; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					rErr := collector.RunOne(ctx)
					if rErr == io.EOF {
						return
					}
					require.NoError(t, rErr)
				}
			}()
		}

		wg.Wait()
		collected := collector.Items()
		require.Len(t, collected, s.itemCount)
	}

	t.Run("Scenario_Concurrent_Drain", func(t *testing.T) {
		check(t, testScenario{
			name:       "concurrent workers draining collector",
			itemCount:  100,
			goroutines: 4,
		})
	})
}
