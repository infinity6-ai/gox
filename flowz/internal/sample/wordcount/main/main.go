// Package main provides a standalone CLI command to run the flowz wordcount pipeline over files or stdin.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/infinity6-ai/gox/flowz/internal/sample/wordcount"
	"github.com/spf13/cobra"
)

// PrepareOptions configures I/O streams for the wordcount CLI command.
type PrepareOptions struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// Prepare configures and returns the root Cobra command for the wordcount sample.
func Prepare(ctx context.Context, opts PrepareOptions) *cobra.Command {
	var format string

	cmd := &cobra.Command{
		Use:   "wordcount <file|->",
		Short: "Count and rank word frequencies from a text file or standard input",
		Long: `Wordcount is a sample data pipeline built on flowz.
It streams lines of text into vectorized splits, counts words in parallel across multi-core workers,
and outputs ranked frequency tallies.

Pass a file path or '-' to read from standard input.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var reader io.Reader

			if args[0] == "-" {
				reader = cmd.InOrStdin()
			} else {
				filePath := args[0]
				file, err := os.Open(filePath)
				if err != nil {
					return fmt.Errorf("open file %q: %w", filePath, err)
				}
				defer file.Close()
				reader = file
			}

			results, err := wordcount.RunStream(cmd.Context(), reader, wordcount.Options{})
			if err != nil {
				return fmt.Errorf("run wordcount: %w", err)
			}

			limit := min(len(results), 10)
			results = results[:limit]

			out := cmd.OutOrStdout()
			switch format {
			case "json":
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				if err := enc.Encode(results); err != nil {
					return fmt.Errorf("encode json output: %w", err)
				}
			case "csv":
				if _, err := fmt.Fprintln(out, "word,count"); err != nil {
					return fmt.Errorf("write csv header: %w", err)
				}
				for _, r := range results {
					if _, err := fmt.Fprintf(out, "%s,%d\n", r.Word, r.Count); err != nil {
						return fmt.Errorf("write csv row: %w", err)
					}
				}
			default:
				for _, r := range results {
					if _, err := fmt.Fprintf(out, "%-20s %d\n", r.Word, r.Count); err != nil {
						return fmt.Errorf("write text row: %w", err)
					}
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

	cmd.Flags().StringVarP(&format, "format", "f", "text", "Output format: text, json, csv")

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
