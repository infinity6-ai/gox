//go:build !testcover

package run

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"sync"

	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz/linewriterchannelz"
	"github.com/infinity6-ai/gox/execllel/execllel"
	"github.com/infinity6-ai/gox/execllel/plannedllel"
	"github.com/spf13/cobra"
)

type runFlags struct {
	maxProcs          int
	verbose           bool
	results           string
	withCapturePrefix bool
	captureMaxLine    int
	fastFail          bool
}

// Prepare registers the run command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) {
	parentCmd.AddCommand(NewCommand(ctx))
}

// NewCommand creates and returns a new cobra.Command for the run operation.
func NewCommand(ctx context.Context) *cobra.Command {
	flags := &runFlags{}

	cmd := &cobra.Command{
		Use:           "run <plan.json | ->",
		Short:         "Execute an execllel parallel plan",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var data []byte
			var err error

			if args[0] == "-" {
				data, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read plan from stdin: %w", err)
				}
				if len(data) == 0 {
					return fmt.Errorf("no plan provided via stdin")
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

			var fastFailMu sync.Mutex
			var fastFailed bool

			outWriter := cmd.OutOrStdout()
			errWriter := cmd.ErrOrStderr()

			var errMu sync.Mutex
			printErrLine := func(format string, args ...any) {
				errMu.Lock()
				defer errMu.Unlock()
				fmt.Fprintf(errWriter, format, args...)
			}

			var lineChannel *linewriterchannelz.LineWriterChannel[string]
			var lineWg sync.WaitGroup
			cmdWriters := make(map[string][]*linewriterz.LineWriter)
			var cmdWritersMu sync.Mutex

			maxIDLen := 0
			if flags.withCapturePrefix || flags.verbose {
				for i := range plan.Commands {
					id := plan.Commands[i].Command.ID
					if id == "" {
						id = strconv.Itoa(i)
						plan.Commands[i].Command.ID = id
					}
					if len(id) > maxIDLen {
						maxIDLen = len(id)
					}
				}
			}

			if flags.withCapturePrefix {
				lineChannel = linewriterchannelz.New[string](1024)
				lineWg.Add(1)
				go func() {
					defer lineWg.Done()
					for ev := range lineChannel.Channel() {
						if ev.Type == linewriterchannelz.EventLine && ev.Line != nil {
							sep := "-"
							if ev.Line.Incomplete {
								sep = "+"
							}
							printErrLine("%s %s %s\n", ev.State, sep, ev.Line.Line)
						}
					}
				}()
			}

			plan.BeforeProcess = func(c *plannedllel.Command) error {
				if flags.fastFail {
					fastFailMu.Lock()
					failed := fastFailed
					fastFailMu.Unlock()
					if failed {
						return plannedllel.ErrSkip
					}
				}

				if flags.verbose {
					printErrLine("%-*s * * started\n", maxIDLen, c.Command.ID)
				}

				if flags.withCapturePrefix {
					var maxArgs []int
					if flags.captureMaxLine > 0 {
						maxArgs = []int{flags.captureMaxLine}
					}

					stdoutWriter, err := lineChannel.NewWriter(fmt.Sprintf("%-*s 1", maxIDLen, c.Command.ID), maxArgs...)
					if err != nil {
						return fmt.Errorf("failed to create stdout line writer: %w", err)
					}
					stderrWriter, err := lineChannel.NewWriter(fmt.Sprintf("%-*s 2", maxIDLen, c.Command.ID), maxArgs...)
					if err != nil {
						return fmt.Errorf("failed to create stderr line writer: %w", err)
					}

					cmdWritersMu.Lock()
					cmdWriters[c.Command.ID] = []*linewriterz.LineWriter{stdoutWriter, stderrWriter}
					cmdWritersMu.Unlock()

					c.Command.Stdout = stdoutWriter
					c.Command.Stderr = stderrWriter
				} else {
					c.Command.Stdout = outWriter
					c.Command.Stderr = errWriter
				}
				return nil
			}

			plan.AfterProcess = func(res *plannedllel.Result) (bool, error) {
				if flags.fastFail && res.Result != nil && res.Result.Status != execllel.StatusCompleted && res.Command != nil && !res.Command.IgnoreError {
					fastFailMu.Lock()
					fastFailed = true
					fastFailMu.Unlock()
				}

				if flags.withCapturePrefix && res.Command != nil {
					cmdWritersMu.Lock()
					writers := cmdWriters[res.Command.Command.ID]
					delete(cmdWriters, res.Command.Command.ID)
					cmdWritersMu.Unlock()

					for _, w := range writers {
						_ = w.Close()
					}
				}

				if flags.verbose && res.Command != nil {
					id := res.Command.Command.ID
					if res.IsSkipped {
						printErrLine("%-*s * * skipped\n", maxIDLen, id)
					} else {
						statusStr := "unknown"
						exitStr := "none"
						durStr := "unknown"
						if res.Result != nil {
							statusStr = string(res.Result.Status)
							if res.Result.StartTime != nil && res.Result.EndTime != nil {
								durStr = res.Result.EndTime.Sub(*res.Result.StartTime).String()
							}
							if res.Result.Signal != "" {
								printErrLine("%-*s * * %s (signal: %s, duration: %s)\n", maxIDLen, id, statusStr, res.Result.Signal, durStr)
							} else {
								if res.Result.ExitCode != nil {
									exitStr = fmt.Sprintf("%d", *res.Result.ExitCode)
								}
								printErrLine("%-*s * * %s (exit: %s, duration: %s)\n", maxIDLen, id, statusStr, exitStr, durStr)
							}
						} else {
							printErrLine("%-*s * * %s (exit: %s, duration: %s)\n", maxIDLen, id, statusStr, exitStr, durStr)
						}
					}
				}
				return false, nil
			}

			waitErr := plannedllel.Run(cmd.Context(), &plan)

			if flags.withCapturePrefix {
				_ = lineChannel.Close()
				lineWg.Wait()
			}

			if flags.results != "" {
				encoded, jsonErr := json.MarshalIndent(plan.Results, "", "  ")
				if jsonErr != nil {
					return fmt.Errorf("failed to encode results as json: %w", jsonErr)
				}
				switch flags.results {
				case "-", ":stdout":
					fmt.Fprintln(outWriter, string(encoded))
				case ":stderr":
					fmt.Fprintln(errWriter, string(encoded))
				default:
					if writeErr := os.WriteFile(flags.results, append(encoded, '\n'), 0644); writeErr != nil {
						return fmt.Errorf("failed to write results to %s: %w", flags.results, writeErr)
					}
				}
			}

			if waitErr != nil {
				return fmt.Errorf("execution failed: %w", waitErr)
			}
			return nil
		},
	}

	cmd.Flags().IntVarP(&flags.maxProcs, "max-procs", "j", 0, "Maximum number of parallel processes (default: unlimited)")
	cmd.Flags().BoolVarP(&flags.verbose, "verbose", "v", false, "Display execution summary to stderr")
	cmd.Flags().StringVar(&flags.results, "results", "", "Write JSON execution results to destination (file path, '-', ':stdout', or ':stderr')")
	cmd.Flags().BoolVar(&flags.withCapturePrefix, "with-capture-prefix", false, "Stream process stdout and stderr to stderr with prefixed [id:1] and [id:2] line tags")
	cmd.Flags().IntVar(&flags.captureMaxLine, "capture-max-line", 0, "Maximum line byte size for line capturing before splitting into incomplete chunks (default: 64KB)")
	cmd.Flags().BoolVar(&flags.fastFail, "fast-fail", false, "Do not start any new commands if a command fails (waits for currently running commands)")

	return cmd
}
