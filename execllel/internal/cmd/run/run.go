//go:build !testcover

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/infinity6-ai/gox/execllel/plannedllel"
	"github.com/spf13/cobra"
)

type runFlags struct {
	maxProcs int
	verbose  bool
	results  string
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

			var plan plannedllel.Plan
			if err := json.Unmarshal(data, &plan); err != nil {
				return fmt.Errorf("invalid plan format: %w", err)
			}

			if cmd.Flags().Changed("max-procs") || flags.maxProcs > 0 {
				plan.MaxConcurrency = flags.maxProcs
			}

			outWriter := cmd.OutOrStdout()
			errWriter := cmd.ErrOrStderr()

			plan.BeforeProcess = func(c *plannedllel.Command) error {
				c.Command.Stdout = outWriter
				c.Command.Stderr = errWriter
				return nil
			}

			waitErr := plannedllel.Run(cmd.Context(), &plan)

			if flags.results != "" {
				encoded, jsonErr := json.MarshalIndent(plan.Results, "", "  ")
				if jsonErr != nil {
					return fmt.Errorf("failed to encode results as json: %w", jsonErr)
				}
				switch flags.results {
				case "-", "-stdout":
					fmt.Fprintln(outWriter, string(encoded))
				case "-stderr":
					fmt.Fprintln(errWriter, string(encoded))
				default:
					if writeErr := os.WriteFile(flags.results, append(encoded, '\n'), 0644); writeErr != nil {
						return fmt.Errorf("failed to write results to %s: %w", flags.results, writeErr)
					}
				}
			}

			if flags.verbose {
				fmt.Fprintln(outWriter, "\n--- Execution Summary ---")
				for _, r := range plan.Results {
					if r.IsSkipped {
						fmt.Fprintf(outWriter, "[%s] %s (skipped)\n", "skipped", r.Command.Command.ID)
						continue
					}
					exitStr := "none"
					durStr := "unknown"
					statusStr := "unknown"
					if r.Result != nil {
						statusStr = string(r.Result.Status)
						if r.Result.ExitCode != nil {
							exitStr = fmt.Sprintf("%d", *r.Result.ExitCode)
						}
						if r.Result.StartTime != nil && r.Result.EndTime != nil {
							durStr = r.Result.EndTime.Sub(*r.Result.StartTime).String()
						}
					}
					fmt.Fprintf(outWriter, "[%s] %s (exit: %s, duration: %s)\n", statusStr, r.Command.Command.ID, exitStr, durStr)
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
	cmd.Flags().StringVar(&flags.results, "results", "", "Write JSON execution results to destination (file path, '-', '-stdout', or '-stderr')")

	return cmd
}
