package main_test

import . "github.com/infinity6-ai/gox/flowz/internal/sample/gauges/main"

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitMainGaugesCLI(t *testing.T) {
	type testScenario struct {
		name      string
		args      []string
		expectOut []string
		expectErr []string
		refuseErr []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var outBuf bytes.Buffer
		var errBuf bytes.Buffer

		cmd := Prepare(ctx, PrepareOptions{
			Out: &outBuf,
			Err: &errBuf,
		})
		cmd.SetArgs(s.args)

		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)

		outStr := outBuf.String()
		for _, exp := range s.expectOut {
			require.Contains(t, outStr, exp)
		}

		errStr := errBuf.String()
		for _, exp := range s.expectErr {
			require.Contains(t, errStr, exp)
		}
		for _, ref := range s.refuseErr {
			require.NotContains(t, errStr, ref)
		}
	}

	t.Run("runs gauges CLI with small event count and outputs summary", func(t *testing.T) {
		check(t, testScenario{
			name: "runs gauges CLI with small event count and outputs summary",
			args: []string{
				"-n", "1000",
				"-b", "50",
				"-l", "0s",
				"-r=false",
			},
			expectOut: []string{
				"Pipeline Complete!",
				"Total Events:      1000",
				"Total Batches:",
				"Throughput:",
			},
			expectErr: []string{
				"● event_generator",
				"● event_enricher",
				"● window_aggregator",
				"● cloud_sink",
				"── flowz ──",
			},
			refuseErr: []string{
				"\033[", // Buffer is non-TTY, so no ANSI rewinds
			},
		})
	})

	t.Run("forces in-place cursor rewinds when --in-place flag is provided", func(t *testing.T) {
		check(t, testScenario{
			name: "forces in-place cursor rewinds when --in-place flag is provided",
			args: []string{
				"-n", "5000",
				"-b", "50",
				"-l", "5ms",
				"--in-place",
			},
			expectOut: []string{
				"Pipeline Complete!",
				"Total Events:      5000",
			},
			expectErr: []string{
				"● event_generator",
				"\033[", // In-place forced across multiple ticks
			},
		})
	})

	t.Run("suppresses in-place cursor rewinds when --no-in-place flag is provided", func(t *testing.T) {
		check(t, testScenario{
			name: "suppresses in-place cursor rewinds when --no-in-place flag is provided",
			args: []string{
				"-n", "1000",
				"-b", "50",
				"-l", "0s",
				"--no-in-place",
			},
			expectOut: []string{
				"Pipeline Complete!",
			},
			refuseErr: []string{
				"\033[",
			},
		})
	})

	t.Run("suppresses monitor output when --monitor=false is provided", func(t *testing.T) {
		ctx := context.Background()
		var outBuf bytes.Buffer
		var errBuf bytes.Buffer

		cmd := Prepare(ctx, PrepareOptions{
			Out: &outBuf,
			Err: &errBuf,
		})
		cmd.SetArgs([]string{"-n", "500", "-b", "50", "-l", "0s", "-M=false"})

		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
		require.Contains(t, outBuf.String(), "Pipeline Complete!")
		require.Empty(t, strings.TrimSpace(errBuf.String()))
	})

	t.Run("limits global worker ceiling when -w flag is provided", func(t *testing.T) {
		check(t, testScenario{
			name: "limits global worker ceiling when -w flag is provided",
			args: []string{
				"-n", "1000",
				"-b", "50",
				"-l", "0s",
				"-w", "1",
				"--no-in-place",
			},
			expectOut: []string{
				"Pipeline Complete!",
				"Total Events:      1000",
			},
			expectErr: []string{
				"workers: 0/1",
			},
		})
	})

	t.Run("runs without deadlock under constrained worker pool -w 2 and backpressure latency", func(t *testing.T) {
		check(t, testScenario{
			name: "runs without deadlock under constrained worker pool -w 2 and backpressure latency",
			args: []string{
				"-n", "2000",
				"-b", "50",
				"-l", "2ms",
				"-w", "2",
				"--no-in-place",
			},
			expectOut: []string{
				"Pipeline Complete!",
				"Total Events:      2000",
			},
			expectErr: []string{
				"workers: 0/2",
			},
		})
	})

	t.Run("accepts custom buffer size flag", func(t *testing.T) {
		check(t, testScenario{
			name: "accepts custom buffer size flag",
			args: []string{
				"-n", "500",
				"-b", "50",
				"-B", "16384",
				"-l", "0s",
				"-r=false",
			},
			expectOut: []string{
				"Pipeline Complete!",
				"Total Events:      500",
			},
			expectErr: []string{
				"16.0 KB",
			},
		})
	})
}
