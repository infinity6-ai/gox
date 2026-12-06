// Package cmdgofiles provides CLI commands for inspecting and analyzing Go source files and directory trees.
package cmdgofiles

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles/cmdcheck"
	"github.com/spf13/cobra"
)

// Prepare registers the gofiles command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the cobra command for the gofiles group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gofiles",
		Short: "Go source code and directory analysis commands",
	}

	cmdcheck.Prepare(ctx, cmd)

	return cmd
}
