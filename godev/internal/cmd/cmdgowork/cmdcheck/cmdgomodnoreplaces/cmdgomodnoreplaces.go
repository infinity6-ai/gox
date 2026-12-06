// Package cmdgomodnoreplaces provides the CLI command for checking that no replace directives exist across go.work modules.
package cmdgomodnoreplaces

import (
	"context"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgowork"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

// Prepare registers the gomod-no-replaces command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for gomod-no-replaces.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gomod-no-replaces [go.work]",
		Short: "Fail if any replace directives exist in any go.mod referenced by go.work",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			goworkPath := "go.work"
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				goworkPath = strings.TrimSpace(args[0])
			}

			op := &godevgowork.CheckGomodNoReplaces{
				Gowork: goworkPath,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return err
			}

			return nil
		},
	}

	return cmd
}
