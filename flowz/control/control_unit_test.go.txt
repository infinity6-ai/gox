package control_test

import . "github.com/infinity6-ai/gox/flowz/control"

import (
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/stretchr/testify/require"
)

func TestUnitControlMultiplicativeDecrease(t *testing.T) {
	type testScenario struct {
		name              string
		initialConcur     int
		errorCount        int64
		elementsIn        int64
		latencyNs         int64
		elementsOut       int64
		expectedDecreased bool
		expectedConcur    int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctrl := New(Options{
			InitialConcurrency: s.initialConcur,
			MinConcurrency:     1,
			MaxConcurrency:     32,
			LatencyBaseline:    optionalz.Present(10 * time.Millisecond),
			ErrorThreshold:     0.05,
		})

		snap := metric.TelemetrySnapshot{
			ElementsIn:     s.elementsIn,
			ElementsOut:    s.elementsOut,
			Errors:         s.errorCount,
			TotalLatencyNs: s.latencyNs,
		}

		rec := ctrl.Evaluate(snap)
		require.Equal(t, s.expectedDecreased, rec.Decreased)
		require.Equal(t, s.expectedConcur, rec.Concurrency)
	}

	t.Run("halves_concurrency_when_error_ratio_exceeds_threshold", func(t *testing.T) {
		check(t, testScenario{
			name:              "Error ratio 20% > 5% threshold",
			initialConcur:     8,
			elementsIn:        100,
			elementsOut:       80,
			errorCount:        20,
			expectedDecreased: true,
			expectedConcur:    4,
		})
	})

	t.Run("halves_concurrency_when_latency_spikes_over_2x_baseline", func(t *testing.T) {
		check(t, testScenario{
			name:              "Latency 30ms > 2x 10ms baseline",
			initialConcur:     8,
			elementsIn:        100,
			elementsOut:       10,
			errorCount:        0,
			latencyNs:         (300 * time.Millisecond).Nanoseconds(), // 300ms / 10 = 30ms avg
			expectedDecreased: true,
			expectedConcur:    4,
		})
	})
}

func TestUnitControlAdditiveIncrease(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctrl := New(Options{
			InitialConcurrency: 4,
			MinConcurrency:     1,
			MaxConcurrency:     16,
			LatencyBaseline:    optionalz.Present(50 * time.Millisecond),
			ErrorThreshold:     0.05,
			CooldownTicks:      2,
		})

		// First tick establishes baseline
		snap1 := metric.TelemetrySnapshot{
			ElementsIn:       100,
			ElementsOut:      100,
			InFlight:         4, // saturated
			TotalLatencyNs:   (100 * 10 * time.Millisecond).Nanoseconds(),
			BufferUsedBytes:  500 * 1024,
			BufferLimitBytes: 1024 * 1024,
		}
		rec1 := ctrl.Evaluate(snap1)
		require.Equal(t, 5, rec1.Concurrency)
		require.True(t, rec1.Increased)

		// Second tick with higher throughput and saturated workers
		snap2 := metric.TelemetrySnapshot{
			ElementsIn:       250,
			ElementsOut:      250, // delta = 150 > 100 * 1.02
			InFlight:         5,   // saturated
			TotalLatencyNs:   (250 * 10 * time.Millisecond).Nanoseconds(),
			BufferUsedBytes:  500 * 1024,
			BufferLimitBytes: 1024 * 1024,
		}
		rec2 := ctrl.Evaluate(snap2)
		require.Equal(t, 6, rec2.Concurrency)
		require.True(t, rec2.Increased)
	}

	t.Run("increments_concurrency_when_healthy_and_saturated", func(t *testing.T) {
		check(t, testScenario{
			name: "Additive increase on healthy load",
		})
	})
}

func TestUnitControlBufferBudgeting(t *testing.T) {
	type testScenario struct {
		name             string
		initialBuf       int64
		usedBytes        int64
		limitBytes       int64
		expectedExpanded bool
		expectedShrunk   bool
		expectedBuffer   int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctrl := New(Options{
			InitialBufferBytes: s.initialBuf,
			MinBufferBytes:     100 * 1024,
			MaxBufferBytes:     10 * 1024 * 1024,
		})

		snap := metric.TelemetrySnapshot{
			BufferUsedBytes:  s.usedBytes,
			BufferLimitBytes: s.limitBytes,
		}

		rec := ctrl.Evaluate(snap)
		require.Equal(t, s.expectedExpanded, rec.BufferExpanded)
		require.Equal(t, s.expectedShrunk, rec.BufferShrunk)
		require.Equal(t, s.expectedBuffer, rec.BufferLimitBytes)
	}

	t.Run("expands_buffer_on_burst_load", func(t *testing.T) {
		check(t, testScenario{
			name:             "Fill ratio 90% > 85% expands buffer by 25%",
			initialBuf:       1024 * 1024,
			usedBytes:        900 * 1024,
			limitBytes:       1024 * 1024,
			expectedExpanded: true,
			expectedShrunk:   false,
			expectedBuffer:   int64(1024 * 1024 * 1.25),
		})
	})

	t.Run("shrinks_buffer_on_idle_load", func(t *testing.T) {
		check(t, testScenario{
			name:             "Fill ratio 10% < 25% shrinks buffer by 12.5%",
			initialBuf:       1024 * 1024,
			usedBytes:        100 * 1024,
			limitBytes:       1024 * 1024,
			expectedExpanded: false,
			expectedShrunk:   true,
			expectedBuffer:   int64(float64(1024*1024) * 0.875),
		})
	})
}
