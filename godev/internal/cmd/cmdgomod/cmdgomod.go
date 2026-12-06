// Package cmdgomod provides CLI commands for Go module operations.
package cmdgomod

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdgetuniqueversions"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdsetversion"
	"github.com/spf13/cobra"
)

// Prepare registers the gomod command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the root cobra command for the gomod group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gomod",
		Short: "Go module development commands",
	}

	cmdgetuniqueversions.Prepare(ctx, cmd)
	cmdsetversion.Prepare(ctx, cmd)

	return cmd
}
