// Package main provides a standalone CLI command to run the flowz csvtransform pipeline.
package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/infinity6-ai/gox/commonz/filez"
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

	cmd := &cobra.Command{
		Use:   "csvtransform",
		Short: "Sample data pipeline generating CSVs, streaming them, transforming records, and persisting compressed CSVs",
		Long: `Csvtransform is an end-to-end sample data pipeline built on flowz and fsz.
It generates multi-split CSV files on disk, streams them via flowztkfszreadtable,
transforms each record with flowztkmap, and persists them back to disk as compressed
.csv.gz files using flowztkfszwrite.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			out := cmd.OutOrStdout()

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

			fmt.Fprintf(out, "=== 1. Generating Raw CSV Files in %s ===\n", inputDir)
			genStats, err := csvtransform.GenerateSampleData(cmd.Context(), inputDir)
			if err != nil {
				return fmt.Errorf("generate: %w", err)
			}
			for _, stat := range genStats {
				content, _ := os.ReadFile(stat.Url.Path.String())
				fmt.Fprintf(out, "Created: %s (%d bytes)\n", stat.Url.String(), stat.Size)
				fmt.Fprintf(out, "--- Content ---\n%s", string(content))
			}

			fmt.Fprintf(out, "\n=== 2. Transforming & Writing Back Compressed to %s ===\n", outputDir)
			outStats, err := csvtransform.Run(cmd.Context(), inputDir, outputDir)
			if err != nil {
				return fmt.Errorf("transform: %w", err)
			}
			for _, stat := range outStats {
				decompressed, _ := readGzipFile(stat.Url.Path.String())
				fmt.Fprintf(out, "Wrote: %s (compressed size: %d bytes)\n", stat.Url.String(), stat.Size)
				fmt.Fprintf(out, "--- Decompressed Content ---\n%s", decompressed)
			}

			fmt.Fprintln(out, "=== Sample Completed Successfully ===")
			return nil
		},
	}

	cmd.Flags().StringVar(&inputDir, "input", "", "Optional input directory for generated CSVs")
	cmd.Flags().StringVar(&outputDir, "output", "", "Optional output directory for transformed CSVs")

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
