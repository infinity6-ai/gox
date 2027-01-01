package flowztktmp_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztktmp"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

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
		require.True(t, pipe.IsSplitsStatic())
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

func TestUnitTmpFactoryReplay(t *testing.T) {
	type testScenario struct {
		name     string
		elements []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		pw := flowz.NewPipe[int](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		sp := flowz.NewSliceSplit(s.elements, true)
		_, err := pw.SendSplits(ctx, []flowz.Split[int]{sp})
		require.NoError(t, err)
		pw.Close()

		factory, err := Stage(ctx, pw.GetPipe(), Options[int]{MaxMemory: 1024}, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		defer factory.Close()

		// Replay 1
		p1, err := factory.NewPipe()
		require.NoError(t, err)
		res1, err := flowztkcollect.Collect(ctx, p1, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Equal(t, s.elements, res1)

		// Replay 2
		p2, err := factory.NewPipe()
		require.NoError(t, err)
		res2, err := flowztkcollect.Collect(ctx, p2, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Equal(t, s.elements, res2)

		// Replay 3
		p3, err := factory.NewPipe()
		require.NoError(t, err)
		res3, err := flowztkcollect.Collect(ctx, p3, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Equal(t, s.elements, res3)
	}

	t.Run("Scenario_ThreeReplays", func(t *testing.T) {
		check(t, testScenario{
			name:     "factory supports multiple sequential replays",
			elements: []int{7, 14, 21, 28, 35},
		})
	})
}
