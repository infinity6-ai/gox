//go:build !testcover

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/infinity6-ai/gox/execllel/execllel"
	"github.com/spf13/cobra"
)

// Plan defines a declarative batch of commands with concurrency and environment settings.
type Plan struct {
	Name           string             `json:"name,omitempty"`
	MaxConcurrency int                `json:"max_concurrency,omitempty"`
	BaseDir        string             `json:"base_dir,omitempty"`
	Env            []string           `json:"env,omitempty"`
	Commands       []execllel.Command `json:"commands"`
}

type runFlags struct {
	maxProcs int
	verbose  bool
	output   string
}

// Prepare registers the run command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) {
	parentCmd.AddCommand(NewCommand(ctx))
}

// NewCommand creates and returns a new cobra.Command for the run operation.
func NewCommand(ctx context.Context) *cobra.Command {
	flags := &runFlags{}

	cmd := &cobra.Command{
		Use:   "run [plan.json | -]",
		Short: "Execute an execllel parallel plan",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var data []byte
			var err error

			if len(args) == 0 || args[0] == "-" {
				data, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read plan from stdin: %w", err)
				}
				if len(data) == 0 {
					return fmt.Errorf("no plan provided via stdin or file argument")
				}
			} else {
				data, err = os.ReadFile(args[0])
				if err != nil {
					return fmt.Errorf("failed to read plan file %s: %w", args[0], err)
				}
			}

			var plan Plan
			if err := json.Unmarshal(data, &plan); err != nil {
				return fmt.Errorf("invalid plan format: %w", err)
			}

			maxConcurrency := plan.MaxConcurrency
			if cmd.Flags().Changed("max-procs") || flags.maxProcs > 0 {
				maxConcurrency = flags.maxProcs
			}

			outWriter := cmd.OutOrStdout()
			errWriter := cmd.ErrOrStderr()

			opts := execllel.Options{
				MaxConcurrency: maxConcurrency,
				BeforeProcess: func(c *execllel.Command) error {
					c.Stdout = outWriter
					c.Stderr = errWriter
					return nil
				},
			}

			pool := execllel.New(cmd.Context(), opts)
			defer func() { _ = pool.Close() }()

			for _, c := range plan.Commands {
				if c.Dir == "" && plan.BaseDir != "" {
					c.Dir = plan.BaseDir
				}
				if len(plan.Env) > 0 {
					c.Env = append(plan.Env, c.Env...)
				}
				pool.Push(c)
			}

			waitErr := pool.Wait()

			results := pool.Results()
			if flags.output == "json" {
				encoded, jsonErr := json.MarshalIndent(results, "", "  ")
				if jsonErr != nil {
					return fmt.Errorf("failed to encode results as json: %w", jsonErr)
				}
				fmt.Fprintln(outWriter, string(encoded))
			} else if flags.verbose {
				fmt.Fprintln(outWriter, "\n--- Execution Summary ---")
				for _, r := range results {
					exitStr := "none"
					if r.ExitCode != nil {
						exitStr = fmt.Sprintf("%d", *r.ExitCode)
					}
					durStr := "unknown"
					if r.StartTime != nil && r.EndTime != nil {
						durStr = r.EndTime.Sub(*r.StartTime).String()
					}
					fmt.Fprintf(outWriter, "[%s] %s (exit: %s, duration: %s)\n", r.Status, r.Command.ID, exitStr, durStr)
				}
			}

			if waitErr != nil {
				return fmt.Errorf("execution failed: %w", waitErr)
			}
			return nil
		},
	}

	cmd.Flags().IntVarP(&flags.maxProcs, "max-procs", "j", 0, "Maximum number of parallel processes (default: unlimited)")
	cmd.Flags().BoolVarP(&flags.verbose, "verbose", "v", false, "Display execution summary")
	cmd.Flags().StringVarP(&flags.output, "output", "o", "text", "Output format (text or json)")

	return cmd
}
