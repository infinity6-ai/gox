package metric_test

import . "github.com/infinity6-ai/gox/flowz/core/metric"

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitMetricSnapshot(t *testing.T) {
	type testScenario struct {
		name          string
		mutate        func(m *AtomicMetrics)
		expectedCheck func(t *testing.T, snap TelemetrySnapshot)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		metrics := &AtomicMetrics{}
		s.mutate(metrics)
		snap := metrics.Snapshot()
		s.expectedCheck(t, snap)
	}

	t.Run("returns_accurate_point_in_time_snapshot", func(t *testing.T) {
		check(t, testScenario{
			name: "Populated metrics snapshot",
			mutate: func(m *AtomicMetrics) {
				m.ElementsIn.Store(100)
				m.ElementsOut.Store(95)
				m.BytesIn.Store(1024)
				m.BytesOut.Store(512)
				m.InFlight.Store(5)
				m.Errors.Store(2)
				m.BufferUsedBytes.Store(256)
				m.BufferLimitBytes.Store(1024)
				m.RecordLatency(10 * time.Millisecond)
				m.RecordLatency(25 * time.Millisecond)
				m.RecordLatency(5 * time.Millisecond)
			},
			expectedCheck: func(t *testing.T, snap TelemetrySnapshot) {
				require.Equal(t, int64(100), snap.ElementsIn)
				require.Equal(t, int64(95), snap.ElementsOut)
				require.Equal(t, int64(1024), snap.BytesIn)
				require.Equal(t, int64(512), snap.BytesOut)
				require.Equal(t, int64(5), snap.InFlight)
				require.Equal(t, int64(2), snap.Errors)
				require.Equal(t, int64(256), snap.BufferUsedBytes)
				require.Equal(t, int64(1024), snap.BufferLimitBytes)
				require.Equal(t, (40 * time.Millisecond).Nanoseconds(), snap.TotalLatencyNs)
				require.Equal(t, (25 * time.Millisecond).Nanoseconds(), snap.MaxLatencyNs)
				require.False(t, snap.Timestamp.IsZero())
			},
		})
	})
}

func TestUnitMetricConcurrentUpdates(t *testing.T) {
	type testScenario struct {
		name       string
		goroutines int
		iterations int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		metrics := &AtomicMetrics{}
		var wg sync.WaitGroup

		for i := 0; i < s.goroutines; i++ {
			wg.Add(1)
			go func(workerID int) {
				defer wg.Done()
				for j := 0; j < s.iterations; j++ {
					metrics.ElementsIn.Add(1)
					metrics.ElementsOut.Add(1)
					metrics.BytesIn.Add(10)
					metrics.BytesOut.Add(10)
					metrics.RecordLatency(time.Duration(j) * time.Microsecond)
				}
			}(i)
		}

		wg.Wait()
		snap := metrics.Snapshot()

		expectedCount := int64(s.goroutines * s.iterations)
		require.Equal(t, expectedCount, snap.ElementsIn)
		require.Equal(t, expectedCount, snap.ElementsOut)
		require.Equal(t, expectedCount*10, snap.BytesIn)
		require.Equal(t, expectedCount*10, snap.BytesOut)
		require.Equal(t, (time.Duration(s.iterations-1) * time.Microsecond).Nanoseconds(), snap.MaxLatencyNs)
	}

	t.Run("concurrent_increments_and_latency_under_race", func(t *testing.T) {
		check(t, testScenario{
			name:       "16 workers x 1000 iterations",
			goroutines: 16,
			iterations: 1000,
		})
	})
}

func TestUnitPipelineSnapshot(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		stage1 := NewStageSnapshotWithWorkers("stage1", TelemetrySnapshot{
			BufferUsedBytes:  750,
			BufferLimitBytes: 1000,
		}, 3)
		stage2 := NewStageSnapshot("stage2", TelemetrySnapshot{
			BufferUsedBytes:  250,
			BufferLimitBytes: 500,
			ActiveWorkers:    1,
		})

		require.Equal(t, "stage1", stage1.Name())
		require.Equal(t, 3, stage1.ActiveWorkers())
		require.Equal(t, 1, stage2.ActiveWorkers())
		require.InDelta(t, 0.75, stage1.BufferSaturation(), 0.001)
		require.InDelta(t, 0.50, stage2.BufferSaturation(), 0.001)

		pipelineSnap := NewPipelineSnapshotWithWorkers(4, 16, stage1, stage2)
		require.Len(t, pipelineSnap.Stages(), 2)
		require.Equal(t, 4, pipelineSnap.ActiveWorkers())
		require.Equal(t, 16, pipelineSnap.MaxWorkers())
		require.Greater(t, pipelineSnap.NumGoroutines(), 0)
		require.Equal(t, int64(1000), pipelineSnap.BufferUsedBytes())
		require.Equal(t, int64(1500), pipelineSnap.BufferLimitBytes())

		found, ok := pipelineSnap.Stage("stage1")
		require.True(t, ok)
		require.Equal(t, stage1, found)

		_, ok = pipelineSnap.Stage("nonexistent")
		require.False(t, ok)
	}

	t.Run("stage_and_pipeline_snapshot_inspection", func(t *testing.T) {
		check(t, testScenario{
			name: "Stage and pipeline snapshot queries",
		})
	})
}

func TestUnitWorkProgress(t *testing.T) {
	type testScenario struct {
		name           string
		snap           TelemetrySnapshot
		expectKnown    bool
		expectProgress float64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		stage := NewStageSnapshot("test_stage", s.snap)
		prog, known := stage.WorkProgress()
		require.Equal(t, s.expectKnown, known)
		if s.expectKnown {
			require.InDelta(t, s.expectProgress, prog, 0.001)
		}
	}

	t.Run("returns_false_when_total_elements_is_nil", func(t *testing.T) {
		check(t, testScenario{
			name:        "Unbounded stream",
			snap:        TelemetrySnapshot{ElementsOut: 50},
			expectKnown: false,
		})
	})

	t.Run("returns_100_percent_when_total_elements_is_zero", func(t *testing.T) {
		check(t, testScenario{
			name: "Empty total",
			snap: TelemetrySnapshot{
				TotalElements: Int64Ptr(0),
				ElementsOut:   0,
			},
			expectKnown:    true,
			expectProgress: 1.0,
		})
	})

	t.Run("computes_progress_based_on_elements_out", func(t *testing.T) {
		check(t, testScenario{
			name: "50 of 100 elements out",
			snap: TelemetrySnapshot{
				TotalElements: Int64Ptr(100),
				ElementsOut:   50,
			},
			expectKnown:    true,
			expectProgress: 0.5,
		})
	})

	t.Run("computes_progress_based_on_elements_in_when_out_is_zero", func(t *testing.T) {
		check(t, testScenario{
			name: "25 of 100 elements in",
			snap: TelemetrySnapshot{
				TotalElements: Int64Ptr(100),
				ElementsIn:    25,
			},
			expectKnown:    true,
			expectProgress: 0.25,
		})
	})

	t.Run("atomic_metrics_set_and_snapshot_total_elements", func(t *testing.T) {
		m := &AtomicMetrics{}
		require.Nil(t, m.TotalElements())

		m.SetTotalElements(500)
		require.NotNil(t, m.TotalElements())
		require.Equal(t, int64(500), *m.TotalElements())

		snap := m.Snapshot()
		require.NotNil(t, snap.TotalElements)
		require.Equal(t, int64(500), *snap.TotalElements)
	})

	t.Run("prioritizes_total_work_and_work_done_over_elements", func(t *testing.T) {
		check(t, testScenario{
			name: "Work units override elements",
			snap: TelemetrySnapshot{
				TotalElements: Int64Ptr(10), // elements would say 1/10 = 10%
				ElementsOut:   1,
				TotalWork:     Int64Ptr(1000), // work says 750/1000 = 75%
				WorkDone:      750,
			},
			expectKnown:    true,
			expectProgress: 0.75,
		})
	})

	t.Run("atomic_metrics_set_and_snapshot_total_work", func(t *testing.T) {
		m := &AtomicMetrics{}
		require.Nil(t, m.TotalWork())
		require.Equal(t, int64(0), m.WorkDone())

		m.SetTotalWork(2000)
		m.SetWorkDone(1500)
		require.NotNil(t, m.TotalWork())
		require.Equal(t, int64(2000), *m.TotalWork())
		require.Equal(t, int64(1500), m.WorkDone())

		snap := m.Snapshot()
		require.NotNil(t, snap.TotalWork)
		require.Equal(t, int64(2000), *snap.TotalWork)
		require.Equal(t, int64(1500), snap.WorkDone)
	})
}
