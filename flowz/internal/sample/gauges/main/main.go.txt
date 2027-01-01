// Package main provides a standalone CLI command running the flowz gauges sample pipeline.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/infinity6-ai/gox/flowz/internal/sample/gauges"
	"github.com/spf13/cobra"
)

// PrepareOptions configures I/O streams for the gauges CLI command.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Prepare configures and returns the root Cobra command for the gauges sample.
func Prepare(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var totalEvents int64
	var batchSize int
	var concurrency int
	var maxWorkers int
	var bufferSize int64
	var latency time.Duration
	var retries bool
	var monitor bool
	var inPlaceFlag bool
	var noInPlaceFlag bool

	cmd := &cobra.Command{
		Use:   "gauges",
		Short: "Demonstrate live in-place telemetry saturation gauges across pipeline stages",
		Long: `Gauges is a sample data streaming and analytics pipeline built on flowz.
It streams events through four concurrent stages:
  1. event_generator  - Produces high-velocity telemetry events into bounded buffers
  2. event_enricher   - Enriches records and flags anomaly spikes
  3. window_aggregator- Rolls up rolling batch metrics
  4. cloud_sink       - Persists summaries with backpressure and simulated retry warnings

Telemetry gauges, element/byte transfer rates, and stage logs render live in-place.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			errWriter := cmd.ErrOrStderr()

			gOpts := gauges.Options{
				TotalEvents:          totalEvents,
				BatchSize:            batchSize,
				MaxConcurrency:       concurrency,
				MaxWorkers:           maxWorkers,
				BufferSize:           bufferSize,
				SimulateLatency:      latency,
				SimulateRetries:      retries,
				Monitor:              monitor,
				MonitorWriter:        errWriter,
				MonitorInPlace:       monitor && !noInPlaceFlag,
				MonitorForceTerminal: monitor && inPlaceFlag,
			}

			res, err := gauges.Run(cmd.Context(), gOpts)
			if err != nil {
				return fmt.Errorf("run gauges: %w", err)
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "\nPipeline Complete!\n")
			fmt.Fprintf(out, "  Total Events:      %d\n", res.TotalEvents)
			fmt.Fprintf(out, "  Total Batches:     %d\n", res.TotalBatches)
			fmt.Fprintf(out, "  Total Anomalies:   %d\n", res.TotalAnomalies)
			fmt.Fprintf(out, "  Duration:          %v\n", res.Duration.Round(time.Millisecond))
			fmt.Fprintf(out, "  Throughput:        %.1f events/sec\n", res.EventsPerSecond)

			return nil
		},
	}

	if opts.In != nil {
		cmd.SetIn(opts.In)
	}
	if opts.Out != nil {
		cmd.SetOut(opts.Out)
	}
	if opts.Err != nil {
		cmd.SetErr(opts.Err)
	}

	cmd.Flags().Int64VarP(&totalEvents, "events", "n", 50_000, "Total number of events to process")
	cmd.Flags().IntVarP(&batchSize, "batch-size", "b", 50, "Number of events per split batch")
	cmd.Flags().IntVarP(&concurrency, "concurrency", "j", 2, "Number of concurrent worker routines per stage")
	cmd.Flags().IntVarP(&maxWorkers, "max-workers", "w", 0, "Maximum global worker routines across all stages (default: 4 * concurrency)")
	cmd.Flags().Int64VarP(&bufferSize, "buffer-size", "B", 32*1024, "Maximum byte capacity threshold for pipe buffers (default 32KB)")
	cmd.Flags().DurationVarP(&latency, "latency", "l", 10*time.Millisecond, "Simulated sink batch I/O latency")
	cmd.Flags().BoolVarP(&retries, "retries", "r", true, "Simulate intermittent transient retries in sink")
	cmd.Flags().BoolVarP(&monitor, "monitor", "M", true, "Enable live console telemetry monitor on stderr")
	cmd.Flags().BoolVarP(&inPlaceFlag, "in-place", "I", false, "Force in-place ANSI cursor updates (default: auto-detected from TTY)")
	cmd.Flags().BoolVar(&noInPlaceFlag, "no-in-place", false, "Disable in-place ANSI cursor updates")

	return cmd
}

func main() {
	ctx := context.Background()
	cmd := Prepare(ctx, PrepareOptions{
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	})
	if err := cmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
