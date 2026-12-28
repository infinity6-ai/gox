package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkflatmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeygroupmem"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktopn"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/spf13/cobra"
)

// WordCount holds a ranked word and its total frequency count.
type WordCount struct {
	Word  string
	Count int
}

// PipelineOptions configures the execution of the WordCount Top-N pipeline.
type PipelineOptions struct {
	TopN     int
	Routines int
}

// PrepareOptions configures I/O streams for the CLI command.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// RunPipeline executes the end-to-end flowz WordCount and Top-N aggregation pipeline.
func RunPipeline(ctx context.Context, r io.Reader, opts PipelineOptions) ([]WordCount, time.Duration, error) {
	if opts.TopN <= 0 {
		opts.TopN = 100
	}
	if opts.Routines <= 0 {
		opts.Routines = 4
	}

	start := time.Now()

	// 1. Ingress: Stream lines from reader using cooperative worker task
	lineTask, linePipe := flowztkio.FromLines(r, flowztkio.LineOptions{
		BatchSize:      256,
		BufferMinBytes: 64 * 1024,
		BufferMaxBytes: 8 * 1024 * 1024,
	})

	// 2. Tokenize lines into lowercase (word, 1) KV pairs
	kvPipe := flowztkflatmap.FlatMap(linePipe, func(line string) []flowztkkey.KV[string, int] {
		fields := strings.Fields(line)
		kvs := make([]flowztkkey.KV[string, int], len(fields))
		for i, f := range fields {
			kvs[i] = flowztkkey.KV[string, int]{
				Key:   strings.ToLower(f),
				Value: 1,
			}
		}
		return kvs
	})

	// 3. Parallel in-memory reduction by key
	reduceTask, countPipe := flowztkkeygroupmem.Reduce(kvPipe, flowztkkeygroupmem.Options{
		BatchSize:      256,
		MaxConcurrency: flowz.Concurrency(opts.Routines),
		BufferMinBytes: 64 * 1024,
		BufferMaxBytes: 8 * 1024 * 1024,
	}, func(a, b int) int {
		return a + b
	})

	// 4. Stream Top-N items ordered by Count DESC, Word ASC
	topTask, topPipe := flowztktopn.TopN(countPipe, flowztktopn.Options[flowztkkey.KV[string, int]]{
		N: opts.TopN,
		Less: func(a, b flowztkkey.KV[string, int]) bool {
			if a.Value != b.Value {
				return a.Value > b.Value
			}
			return a.Key < b.Key
		},
		BatchSize:      100,
		MaxConcurrency: flowz.Concurrency(opts.Routines),
	})

	// 5. Final collector sink
	collector := flowztkcollect.New(topPipe)

	// 6. Schedule cooperative execution across routines
	sched := scheduler.New(scheduler.Options{
		MaxRoutines: opts.Routines,
	})
	sched.Register(lineTask, reduceTask, topTask, collector)

	if err := sched.Run(ctx); err != nil {
		return nil, 0, fmt.Errorf("scheduler run: %w", err)
	}

	elapsed := time.Since(start)

	// Final deterministic sort ensuring identical ranking
	items := collector.Items()
	sort.Slice(items, func(i, j int) bool {
		if items[i].Value != items[j].Value {
			return items[i].Value > items[j].Value
		}
		return items[i].Key < items[j].Key
	})

	if len(items) > opts.TopN {
		items = items[:opts.TopN]
	}

	results := make([]WordCount, len(items))
	for i, item := range items {
		results[i] = WordCount{
			Word:  item.Key,
			Count: item.Value,
		}
	}

	return results, elapsed, nil
}

// Prepare configures and returns the root Cobra command for scenario1_wordcount.
func Prepare(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var inputPath string
	var outputPath string
	var topN int
	var routines int
	var runs int
	var warmup bool
	var metricsPath string

	cmd := &cobra.Command{
		Use:   "scenario1_wordcount [input-file]",
		Short: "Benchmark Scenario 1: Streaming WordCount & Top-N aggregation",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 && inputPath == "" {
				inputPath = args[0]
			}
			if inputPath == "" {
				return fmt.Errorf("input file path required via argument or --input flag")
			}

			if routines <= 0 {
				routines = 4
			}
			if topN <= 0 {
				topN = 100
			}
			if runs <= 0 {
				runs = 1
			}

			openInput := func() (io.ReadCloser, error) {
				if inputPath == "-" {
					return io.NopCloser(cmd.InOrStdin()), nil
				}
				f, err := os.Open(inputPath)
				if err != nil {
					return nil, fmt.Errorf("open input file %q: %w", inputPath, err)
				}
				return f, nil
			}

			// Optional warm-up run
			if warmup {
				r, err := openInput()
				if err != nil {
					return err
				}
				_, _, _ = RunPipeline(cmd.Context(), r, PipelineOptions{
					TopN:     topN,
					Routines: routines,
				})
				_ = r.Close()
			}

			var finalResults []WordCount
			var totalDuration time.Duration

			for i := 0; i < runs; i++ {
				r, err := openInput()
				if err != nil {
					return err
				}

				results, duration, err := RunPipeline(cmd.Context(), r, PipelineOptions{
					TopN:     topN,
					Routines: routines,
				})
				_ = r.Close()
				if err != nil {
					return fmt.Errorf("run %d failed: %w", i+1, err)
				}

				finalResults = results
				totalDuration += duration

				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "[flowz] Run %d/%d: %v\n", i+1, runs, duration); err != nil {
					return fmt.Errorf("write run log: %w", err)
				}
			}

			avgDuration := totalDuration / time.Duration(runs)
			if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "[flowz] Monotonic average duration: %v (across %d runs)\n", avgDuration, runs); err != nil {
				return fmt.Errorf("write summary log: %w", err)
			}

			// Write JSON metrics if requested
			if metricsPath != "" {
				metricsData := map[string]any{
					"engine":               "flowz",
					"compute_duration_ms":  avgDuration.Milliseconds(),
					"compute_duration_str": avgDuration.String(),
					"items_count":          len(finalResults),
				}
				raw, err := json.MarshalIndent(metricsData, "", "  ")
				if err != nil {
					return fmt.Errorf("marshal metrics: %w", err)
				}
				if err := os.WriteFile(metricsPath, raw, 0644); err != nil {
					return fmt.Errorf("write metrics file %q: %w", metricsPath, err)
				}
			}

			// Output top results (TSV format: word\tcount)
			var outWriter io.Writer = cmd.OutOrStdout()
			var closeOut func() error

			if outputPath != "" && outputPath != "-" {
				f, err := os.Create(outputPath)
				if err != nil {
					return fmt.Errorf("create output file %q: %w", outputPath, err)
				}
				outWriter = f
				closeOut = f.Close
			}
			if closeOut != nil {
				defer closeOut()
			}

			for _, item := range finalResults {
				if _, err := fmt.Fprintf(outWriter, "%s\t%d\n", item.Word, item.Count); err != nil {
					return fmt.Errorf("write tsv output: %w", err)
				}
			}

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

	cmd.Flags().StringVarP(&inputPath, "input", "i", "", "Path to input text file")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Path to output TSV file (default stdout)")
	cmd.Flags().IntVar(&topN, "top", 100, "Number of top word frequencies to retain")
	cmd.Flags().IntVar(&routines, "routines", 4, "Number of concurrent scheduler worker routines")
	cmd.Flags().IntVar(&runs, "runs", 1, "Number of measured runs to execute")
	cmd.Flags().BoolVar(&warmup, "warmup", false, "Execute a warm-up run before timing")
	cmd.Flags().StringVar(&metricsPath, "metrics-file", "", "Path to write JSON execution metrics")

	return cmd
}

func main() {
	cmd := Prepare(context.Background(), PrepareOptions{})
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
