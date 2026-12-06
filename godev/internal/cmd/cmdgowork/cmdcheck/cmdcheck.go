// Package cmdcheck provides CLI commands for checking go.work workspaces.
package cmdcheck

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdcyclic"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdcyclicimports"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdgomodnoreplaces"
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
		Short: "Go workspace verification and check commands",
	}

	cmdcyclic.Prepare(ctx, cmd)
	cmdcyclicimports.Prepare(ctx, cmd)
	cmdgomodnoreplaces.Prepare(ctx, cmd)

	return cmd
}
