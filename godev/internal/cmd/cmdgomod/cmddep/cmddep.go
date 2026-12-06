// Package cmddep provides CLI commands for Go module dependency operations.
package cmddep

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmddep/cmdgetuniqueversions"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmddep/cmdgetversions"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmddep/cmdsetversion"
	"github.com/spf13/cobra"
)

// Prepare registers the dep command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the cobra command for the dep group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "dep",
		Short: "Go module dependency commands",
	}

	cmdgetuniqueversions.Prepare(ctx, cmd)
	cmdgetversions.Prepare(ctx, cmd)
	cmdsetversion.Prepare(ctx, cmd)

	return cmd
}
