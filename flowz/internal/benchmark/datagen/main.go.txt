package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// PrepareOptions configures I/O streams for the datagen CLI command.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Prepare configures and returns the root Cobra command for the benchmark datagen utility.
func Prepare(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var sizeMB int
	var formatStr string
	var outPath string
	var outDir string
	var seed int64

	cmd := &cobra.Command{
		Use:   "datagen",
		Short: "Generate deterministic synthetic datasets for flowz benchmarks",
		Long: `Datagen produces repeatable, deterministic synthetic datasets of exact size for
benchmarking flowz against competitors like PySpark. Supports text, csv, and ndjson formats.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if sizeMB <= 0 {
				return fmt.Errorf("size-mb must be greater than 0, got %d", sizeMB)
			}

			fmtEnum := Format(formatStr)
			switch fmtEnum {
			case FormatText, FormatCSV, FormatNDJSON:
			default:
				return fmt.Errorf("unsupported format %q: valid formats are text, csv, ndjson", formatStr)
			}

			// Determine output destination
			var destWriter io.Writer = cmd.OutOrStdout()
			var closeFn func() error

			if outDir != "" {
				if err := os.MkdirAll(outDir, 0755); err != nil {
					return fmt.Errorf("create output directory %q: %w", outDir, err)
				}
				ext := "txt"
				if fmtEnum == FormatCSV {
					ext = "csv"
				} else if fmtEnum == FormatNDJSON {
					ext = "ndjson"
				}
				outPath = filepath.Join(outDir, "dataset."+ext)
			}

			if outPath != "" && outPath != "-" {
				f, err := os.Create(outPath)
				if err != nil {
					return fmt.Errorf("create output file %q: %w", outPath, err)
				}
				destWriter = f
				closeFn = f.Close
			}

			if closeFn != nil {
				defer closeFn()
			}

			targetBytes := int64(sizeMB) * 1024 * 1024
			written, err := Generate(cmd.Context(), destWriter, Options{
				TargetSizeBytes: targetBytes,
				Format:          fmtEnum,
				Seed:            seed,
			})
			if err != nil {
				return fmt.Errorf("generate dataset: %w", err)
			}

			if outPath != "" && outPath != "-" {
				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "Generated %d bytes (%s) -> %s\n", written, fmtEnum, outPath); err != nil {
					return fmt.Errorf("write status log: %w", err)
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

	cmd.Flags().IntVar(&sizeMB, "size-mb", 10, "Target dataset size in megabytes")
	cmd.Flags().StringVarP(&formatStr, "format", "f", "text", "Dataset format: text, csv, ndjson")
	cmd.Flags().StringVar(&outPath, "out", "", "Output file path (use '-' for stdout)")
	cmd.Flags().StringVar(&outDir, "out-dir", "", "Output directory path (generates dataset.<ext>)")
	cmd.Flags().Int64Var(&seed, "seed", 42, "Deterministic pseudo-random seed")

	return cmd
}

func main() {
	cmd := Prepare(context.Background(), PrepareOptions{})
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
