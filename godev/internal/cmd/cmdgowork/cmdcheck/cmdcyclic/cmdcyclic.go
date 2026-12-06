// Package cmdcyclic provides the CLI command for checking for cyclic dependencies across go.work modules.
package cmdcyclic

import (
	"context"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgowork"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

type cyclicOptions struct {
	includeTests bool
}

// Prepare registers the cyclic command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for cyclic.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &cyclicOptions{}

	cmd := &cobra.Command{
		Use:   "cyclic [go.work]",
		Short: "Fail if any circular dependency paths exist across go.work modules",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			goworkPath := "go.work"
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				goworkPath = strings.TrimSpace(args[0])
			}

			op := &godevgowork.CheckCyclic{
				Gowork:       goworkPath,
				IncludeTests: opts.includeTests,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return err
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&opts.includeTests, "include-tests", false, "Include test files (*_test.go) when analyzing imports")

	return cmd
}
