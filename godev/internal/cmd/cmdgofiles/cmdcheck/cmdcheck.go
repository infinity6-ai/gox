// Package cmdcheck provides CLI commands for checking Go files and code trees.
package cmdcheck

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles/cmdcheck/cmdcyclicimports"
	"github.com/spf13/cobra"
)

// Prepare registers the check command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the cobra command for the check group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Go files verification and check commands",
	}

	cmdcyclicimports.Prepare(ctx, cmd)

	return cmd
}
