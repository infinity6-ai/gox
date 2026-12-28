package flowztktmp_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztktmp"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitTmpInMemory(t *testing.T) {
	type testScenario struct {
		name     string
		splits   [][]int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splits {
			sp := flowz.NewSliceSplit(spData, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		opts := Options[int]{
			MaxMemory:   1024 * 1024,
			DisableDisk: false,
		}

		factory, err := Stage(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		defer factory.Close()

		require.False(t, factory.IsOnDisk())
		require.Equal(t, len(s.splits), factory.SplitTotal())
		require.Equal(t, len(s.expected), factory.ElementTotal())

		// First playback
		pipe1, err := factory.NewPipe()
		require.NoError(t, err)
		require.True(t, pipe1.IsSplitsOrdered())
		require.True(t, pipe1.IsElementsOrdered())

		items1, err := flowztkcollect.Collect(ctx, pipe1, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		require.Equal(t, s.expected, items1)

		// Replay playback
		pipe2, err := factory.NewPipe()
		require.NoError(t, err)
		items2, err := flowztkcollect.Collect(ctx, pipe2, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		require.Equal(t, s.expected, items2)
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:     "empty input pipe",
			splits:   nil,
			expected: []int{},
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:     "single split preserved in memory",
			splits:   [][]int{{1, 2, 3, 4, 5}},
			expected: []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Scenario_MultiSplits", func(t *testing.T) {
		check(t, testScenario{
			name:     "multiple splits preserved in memory",
			splits:   [][]int{{10, 20}, {30, 40, 50}, {60}},
			expected: []int{10, 20, 30, 40, 50, 60},
		})
	})
}

func TestUnitTmpDiskOnly(t *testing.T) {
	type testScenario struct {
		name     string
		splits   [][]int
		expected []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := t.TempDir()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splits {
			sp := flowz.NewSliceSplit(spData, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		opts := Options[int]{
			MaxMemory: 0, // Disk only
			TempDir:   tmpDir,
		}

		factory, err := Stage(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)

		require.True(t, factory.IsOnDisk())
		require.Equal(t, len(s.splits), factory.SplitTotal())
		require.Equal(t, len(s.expected), factory.ElementTotal())

		// First playback from disk
		pipe1, err := factory.NewPipe()
		require.NoError(t, err)
		items1, err := flowztkcollect.Collect(ctx, pipe1, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		require.Equal(t, s.expected, items1)

		// Replay playback from disk
		pipe2, err := factory.NewPipe()
		require.NoError(t, err)
		items2, err := flowztkcollect.Collect(ctx, pipe2, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		require.Equal(t, s.expected, items2)

		// Teardown cleans up files
		err = factory.Close()
		require.NoError(t, err)

		// Calling NewPipe after Close fails
		_, err = factory.NewPipe()
		require.ErrorIs(t, err, ErrClosed)
	}

	t.Run("Scenario_DiskOnlySingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:     "disk only single split",
			splits:   [][]int{{100, 200, 300}},
			expected: []int{100, 200, 300},
		})
	})

	t.Run("Scenario_DiskOnlyMultiSplits", func(t *testing.T) {
		check(t, testScenario{
			name:     "disk only multiple splits",
			splits:   [][]int{{1, 2}, {3, 4, 5}, {6, 7, 8, 9}},
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8, 9},
		})
	})
}

func TestUnitTmpAutoSpill(t *testing.T) {
	type testScenario struct {
		name      string
		maxMemory int64
		splits    [][]int
		expected  []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := t.TempDir()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splits {
			sp := flowz.NewSliceSplit(spData, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		opts := Options[int]{
			MaxMemory:   s.maxMemory, // Tiny memory budget triggers auto-spill
			DisableDisk: false,
			TempDir:     tmpDir,
		}

		factory, err := Stage(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		defer factory.Close()

		require.True(t, factory.IsOnDisk())
		require.Equal(t, len(s.splits), factory.SplitTotal())
		require.Equal(t, len(s.expected), factory.ElementTotal())

		pipe, err := factory.NewPipe()
		require.NoError(t, err)
		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		require.Equal(t, s.expected, items)
	}

	t.Run("Scenario_AutoSpillMidStream", func(t *testing.T) {
		check(t, testScenario{
			name:      "spills to disk when memory threshold exceeded",
			maxMemory: 8, // Exceeded after 1-2 elements
			splits:    [][]int{{1, 2, 3}, {4, 5, 6}, {7, 8, 9, 10}},
			expected:  []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		})
	})

	t.Run("Scenario_AutoSpillAfterSplitCommitted", func(t *testing.T) {
		check(t, testScenario{
			name:      "spills previously committed in-memory split to disk",
			maxMemory: 12, // 1 int fits (8 bytes), next split exceeds
			splits:    [][]int{{42}, {100, 200}},
			expected:  []int{42, 100, 200},
		})
	})
}

func TestUnitTmpMemoryLimitExceeded(t *testing.T) {
	type testScenario struct {
		name        string
		maxMemory   int64
		disableDisk bool
		splits      [][]int
		expectError error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splits {
			sp := flowz.NewSliceSplit(spData, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		opts := Options[int]{
			MaxMemory:   s.maxMemory,
			DisableDisk: s.disableDisk,
		}

		_, err := Stage(ctx, pw.GetPipe(), opts, scheduler.Options{MaxRoutines: 2})
		require.ErrorIs(t, err, s.expectError)
	}

	t.Run("Scenario_ExceedsMemoryWithDiskDisabled", func(t *testing.T) {
		check(t, testScenario{
			name:        "returns ErrMemoryLimitExceeded when exceeding MaxMemory with DisableDisk",
			maxMemory:   8,
			disableDisk: true,
			splits:      [][]int{{1, 2, 3, 4, 5}},
			expectError: ErrMemoryLimitExceeded,
		})
	})
}

func TestUnitTmpInvalidOptions(t *testing.T) {
	type testScenario struct {
		name        string
		opts        Options[int]
		nilPipe     bool
		expectError error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var in flowz.Pipe[int]
		if !s.nilPipe {
			pw := flowz.NewPipe[int](flowz.BufferOptions{})
			pw.Close()
			in = pw.GetPipe()
		}

		_, _, err := New(in, s.opts)
		require.ErrorIs(t, err, s.expectError)
	}

	t.Run("Scenario_NilPipe", func(t *testing.T) {
		check(t, testScenario{
			name:        "nil pipe returns ErrInvalidOptions",
			nilPipe:     true,
			opts:        Options[int]{MaxMemory: 1024},
			expectError: ErrInvalidOptions,
		})
	})

	t.Run("Scenario_NegativeMemory", func(t *testing.T) {
		check(t, testScenario{
			name:        "negative MaxMemory returns ErrInvalidOptions",
			nilPipe:     false,
			opts:        Options[int]{MaxMemory: -1},
			expectError: ErrInvalidOptions,
		})
	})

	t.Run("Scenario_ZeroMemoryAndDisableDisk", func(t *testing.T) {
		check(t, testScenario{
			name:        "zero MaxMemory with DisableDisk returns ErrInvalidOptions",
			nilPipe:     false,
			opts:        Options[int]{MaxMemory: 0, DisableDisk: true},
			expectError: ErrInvalidOptions,
		})
	})
}

func TestUnitTmpLifecycle(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{})
		pw.Close()

		tmpDir, err := os.MkdirTemp("", "flowztktmp-test-*")
		require.NoError(t, err)
		defer os.RemoveAll(tmpDir)

		task, factory, err := New(pw.GetPipe(), Options[int]{
			MaxMemory: 0,
			TempDir:   tmpDir,
		})
		require.NoError(t, err)
		require.NotNil(t, task)
		require.NotNil(t, factory)

		// Before scheduler runs, factory is not ready
		_, err = factory.NewPipe()
		require.ErrorIs(t, err, ErrNotReady)

		// Run scheduler
		sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
		sched.Register(task)
		err = sched.Run(ctx)
		require.NoError(t, err)

		// Now ready
		pipe, err := factory.NewPipe()
		require.NoError(t, err)
		require.NotNil(t, pipe)

		// Close factory
		err = factory.Close()
		require.NoError(t, err)

		// After close, NewPipe returns ErrClosed
		_, err = factory.NewPipe()
		require.ErrorIs(t, err, ErrClosed)
	}

	t.Run("Scenario_ReadinessAndCloseTransition", func(t *testing.T) {
		check(t, testScenario{name: "ReadinessAndCloseTransition"})
	})
}

func TestUnitTmpPreservesSplitBoundaries(t *testing.T) {
	type testScenario struct {
		name       string
		splitsData [][]string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[string](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		for _, spData := range s.splitsData {
			sp := flowz.NewSliceSplit(spData, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[string]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		factory, err := Stage(ctx, pw.GetPipe(), Options[string]{MaxMemory: 0}, scheduler.Options{MaxRoutines: 2})
		require.NoError(t, err)
		defer factory.Close()

		pipe, err := factory.NewPipe()
		require.NoError(t, err)

		// Read individual splits to verify boundaries
		splitBuf := make([]flowz.Split[string], len(s.splitsData)+1)
		n, err := pipe.ReadSplits(ctx, splitBuf)
		require.NoError(t, err)
		require.Equal(t, len(s.splitsData), n)

		for i := 0; i < n; i++ {
			sp := splitBuf[i]
			defer sp.Close()

			rem, ok := sp.ElementTotal().Get()
			require.True(t, ok)
			require.Equal(t, len(s.splitsData[i]), rem)

			items := make([]string, len(s.splitsData[i]))
			readN, rErr := sp.Read(ctx, items, len(items))
			require.NoError(t, rErr)
			require.Equal(t, len(s.splitsData[i]), readN)
			require.Equal(t, s.splitsData[i], items)
		}
	}

	t.Run("Scenario_StringSplitsPreserved", func(t *testing.T) {
		check(t, testScenario{
			name: "preserves separate split boundaries with string payloads",
			splitsData: [][]string{
				{"alpha", "beta"},
				{"gamma", "delta", "epsilon"},
				{"zeta"},
			},
		})
	})
}

func TestUnitTmpMetadataAndInspection(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit([]int{10, 20, 30}, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		taskStage, factory, err := New(pw.GetPipe(), Options[int]{
			MaxMemory: 0, // disk mode
		})
		require.NoError(t, err)
		require.NotNil(t, taskStage.Factory())

		sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
		sched.Register(taskStage)
		require.NoError(t, sched.Run(ctx))
		defer factory.Close()

		require.Greater(t, factory.ByteSize(), int64(0))

		pipe, err := factory.NewPipe()
		require.NoError(t, err)

		require.Equal(t, "flowztktmp_pipe", pipe.GetName())
		require.False(t, pipe.IsFull())
		require.Equal(t, 3, pipe.IsReadyToRead())
		require.Equal(t, 1, pipe.IsReadyNewSplits())

		metrics := pipe.GetMetrics()
		require.Equal(t, int64(3), metrics.ElementsIn)

		// Read split and verify IsOrdered
		var splitBuf [1]flowz.Split[int]
		n, err := pipe.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)
		defer splitBuf[0].Close()

		require.True(t, splitBuf[0].IsOrdered())
	}

	t.Run("Scenario_InspectAllMetadata", func(t *testing.T) {
		check(t, testScenario{name: "InspectAllMetadata"})
	})
}
