// Package cmdreplace provides CLI commands for managing go.mod replace directives.
package cmdreplace

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdreplace/cmdmonorepo"
	"github.com/spf13/cobra"
)

// Prepare registers the replace command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the cobra command for the replace group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "replace",
		Short: "Go module replace directive commands",
	}

	cmdmonorepo.Prepare(ctx, cmd)

	return cmd
}
