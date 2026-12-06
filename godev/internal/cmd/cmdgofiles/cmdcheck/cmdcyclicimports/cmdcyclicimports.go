// Package cmdcyclicimports provides the CLI command for checking cyclic imports across Go files and directories.
package cmdcyclicimports

import (
	"context"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgofiles"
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
		Use:   "cyclic-imports [dir]",
		Short: "Fail if any circular dependency paths exist across Go files and directory hierarchies",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				dir = strings.TrimSpace(args[0])
			}

			op := &godevgofiles.CheckCyclicImports{
				Dir:          dir,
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
