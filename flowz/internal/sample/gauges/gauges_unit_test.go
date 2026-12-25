package gauges_test

import . "github.com/infinity6-ai/gox/flowz/internal/sample/gauges"

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitGaugesPipeline(t *testing.T) {
	type testScenario struct {
		name            string
		totalEvents     int64
		batchSize       int
		concurrency     int
		simulateLatency time.Duration
		simulateRetries bool
		expectedEvents  int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var monBuf bytes.Buffer
		res, err := Run(ctx, Options{
			TotalEvents:     s.totalEvents,
			BatchSize:       s.batchSize,
			MaxConcurrency:  s.concurrency,
			SimulateLatency: s.simulateLatency,
			SimulateRetries: s.simulateRetries,
			Monitor:         true,
			MonitorWriter:   &monBuf,
			MonitorInPlace:  false,
		})
		require.NoError(t, err)
		require.Equal(t, s.expectedEvents, res.TotalEvents)
		require.Greater(t, res.TotalBatches, int64(0))
		require.GreaterOrEqual(t, res.TotalAnomalies, int64(0))
		require.Greater(t, res.EventsPerSecond, float64(0))

		monOutput := monBuf.String()
		require.Contains(t, monOutput, "● event_generator")
		require.Contains(t, monOutput, "● event_enricher")
		require.Contains(t, monOutput, "● window_aggregator")
		require.Contains(t, monOutput, "● cloud_sink")
		require.Contains(t, monOutput, "── flowz ──")
	}

	t.Run("runs small event pipeline with live monitor output", func(t *testing.T) {
		check(t, testScenario{
			name:           "runs small event pipeline with live monitor output",
			totalEvents:    1000,
			batchSize:      50,
			concurrency:    2,
			expectedEvents: 1000,
		})
	})

	t.Run("processes events with simulated backpressure latency and retries", func(t *testing.T) {
		check(t, testScenario{
			name:            "processes events with simulated backpressure latency and retries",
			totalEvents:     2000,
			batchSize:       100,
			concurrency:     4,
			simulateLatency: 100 * time.Microsecond,
			simulateRetries: true,
			expectedEvents:  2000,
		})
	})
}
