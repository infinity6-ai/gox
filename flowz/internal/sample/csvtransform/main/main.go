// Package main provides a standalone CLI command to run the flowz csvtransform pipeline with live gauges.
package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/internal/sample/csvtransform"
	"github.com/spf13/cobra"
)

// PrepareOptions configures I/O streams for the csvtransform CLI command.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

func readGzipFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gz.Close()

	data, err := io.ReadAll(gz)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Prepare configures and returns the root Cobra command for the csvtransform sample.
func Prepare(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var inputDir string
	var outputDir string
	var records int
	var batchSize int
	var latency time.Duration
	var routines int
	var monitor bool
	var inPlace bool

	cmd := &cobra.Command{
		Use:   "csvtransform",
		Short: "Sample data pipeline generating CSVs, streaming them, transforming records, and persisting compressed CSVs",
		Long: `Csvtransform is an end-to-end sample data pipeline built on flowz and fsz.
It generates multi-split CSV files on disk, streams them via flowztkfszreadtable,
transforms each record with flowztkmap (with simulated latency), and persists them back
as compressed .csv.gz files using flowztkfszwrite while rendering live telemetry gauges.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()
			errWriter := cmd.ErrOrStderr()

			cleanup := false
			if inputDir == "" || outputDir == "" {
				tmpDir := filez.CreateTempDir("flowz-csvtransform-cli")
				if inputDir == "" {
					inputDir = tmpDir + "/input"
				}
				if outputDir == "" {
					outputDir = tmpDir + "/output"
				}
				cleanup = true
				defer func() {
					if cleanup {
						_ = os.RemoveAll(tmpDir)
					}
				}()
			}

			cOpts := csvtransform.Options{
				RecordCount:    records,
				BatchSize:      batchSize,
				Latency:        latency,
				Monitor:        monitor,
				MonitorWriter:  errWriter,
				MonitorInPlace: inPlace,
				MaxRoutines:    routines,
			}

			fmt.Fprintf(out, "=== Phase 1: Generating %d Raw CSV Records into %s ===\n", records, inputDir)
			genStart := time.Now()
			genStats, err := csvtransform.GenerateSampleData(cmd.Context(), inputDir, cOpts)
			if err != nil {
				return fmt.Errorf("generate: %w", err)
			}
			fmt.Fprintf(out, "Phase 1 Complete: Generated %d part files in %v\n", len(genStats), time.Since(genStart).Round(time.Millisecond))

			fmt.Fprintf(out, "\n=== Phase 2: Streaming Read -> Transform -> Write Back (.csv.gz) into %s ===\n", outputDir)
			txStart := time.Now()
			inputUrl := urlz.MustParse("file://" + inputDir)
			outputUrl := urlz.MustParse("file://" + outputDir)
			outStats, err := csvtransform.Transform(cmd.Context(), inputUrl, outputUrl, cOpts)
			if err != nil {
				return fmt.Errorf("transform: %w", err)
			}
			fmt.Fprintf(out, "Phase 2 Complete: Written %d compressed files in %v\n", len(outStats), time.Since(txStart).Round(time.Millisecond))

			if len(outStats) > 0 {
				sampleContent, _ := readGzipFile(outStats[0].Url.Path.String())
				lines := splitLines(sampleContent, 5)
				fmt.Fprintf(out, "\nSample Output Preview (%s):\n%s\n", outStats[0].Url.String(), lines)
			}

			fmt.Fprintln(out, "=== Pipeline Completed Successfully ===")
			return nil
		},
	}

	cmd.Flags().StringVar(&inputDir, "input", "", "Input directory for generated CSVs")
	cmd.Flags().StringVar(&outputDir, "output", "", "Output directory for transformed CSVs")
	cmd.Flags().IntVarP(&records, "records", "n", 3000, "Total number of records to process")
	cmd.Flags().IntVarP(&batchSize, "batch-size", "b", 150, "Records per split batch")
	cmd.Flags().DurationP("latency", "l", 500*time.Microsecond, "Simulated per-record processing latency")
	cmd.Flags().IntVarP(&routines, "routines", "j", 4, "Number of concurrent scheduler worker routines")
	cmd.Flags().BoolVarP(&monitor, "monitor", "M", true, "Enable live console telemetry gauges on stderr")
	cmd.Flags().BoolVarP(&inPlace, "in-place", "I", true, "Render gauges in place using ANSI cursor rewinds")

	if opts.In != nil {
		cmd.SetIn(opts.In)
	}
	if opts.Out != nil {
		cmd.SetOut(opts.Out)
	}
	if opts.Err != nil {
		cmd.SetErr(opts.Err)
	}

	return cmd
}

func splitLines(content string, maxLines int) string {
	var out []string
	count := 0
	for _, l := range splitByLine(content) {
		if count >= maxLines {
			out = append(out, "...")
			break
		}
		out = append(out, l)
		count++
	}
	return joinLines(out)
}

func splitByLine(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

func joinLines(lines []string) string {
	res := ""
	for _, l := range lines {
		res += l + "\n"
	}
	return res
}

func main() {
	ctx := context.Background()
	cmd := Prepare(ctx, PrepareOptions{
		In:  os.Stdin,
		Out: os.Stdout,
		Err: os.Stderr,
	})
	if err := cmd.ExecuteContext(ctx); err != nil {
		os.Exit(1)
	}
}
