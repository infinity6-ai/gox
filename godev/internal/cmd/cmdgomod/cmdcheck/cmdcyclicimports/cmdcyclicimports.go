// Package cmdcyclicimports provides the CLI command for checking cyclic imports for a module and its hierarchy.
package cmdcyclicimports

import (
	"context"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

type cyclicImportsOptions struct {
	includeTests bool
}

// Prepare registers the cyclic-imports command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for cyclic-imports.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &cyclicImportsOptions{}

	cmd := &cobra.Command{
		Use:          "cyclic-imports [go.mod]",
		Short:        "Fail if any circular dependency paths exist across module dependencies and submodules",
		Args:         cobra.MaximumNArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			gomodPath := "go.mod"
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				gomodPath = strings.TrimSpace(args[0])
			}

			op := &godevgomod.CheckCyclicImports{
				Gomod:        gomodPath,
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
