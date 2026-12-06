// Package cmdgowork provides CLI commands for Go workspace operations.
package cmdgowork

import (
	"context"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdgomodreplaces"
	"github.com/spf13/cobra"
)

// Prepare registers the gowork command group under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns the cobra command for the gowork group.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gowork",
		Short: "Go workspace development commands",
	}

	cmdgomodreplaces.Prepare(ctx, cmd)
	cmdcheck.Prepare(ctx, cmd)

	return cmd
}
