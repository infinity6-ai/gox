// Package cmdgomodreplaces provides the CLI command for managing monorepo replaces based on go.work.
package cmdgomodreplaces

import (
	"context"
	"fmt"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgowork"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

type gomodReplacesOptions struct {
	on  bool
	off bool
}

// Prepare registers the gomod-replaces command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for gomod-replaces.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &gomodReplacesOptions{}

	cmd := &cobra.Command{
		Use:   "gomod-replaces [go.work]",
		Short: "Toggle relative replace directives on or off across go.mod files in go.work",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (opts.on && opts.off) || (!opts.on && !opts.off) {
				return fmt.Errorf("must specify either --on or --off")
			}

			goworkPath := "go.work"
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				goworkPath = strings.TrimSpace(args[0])
			}

			op := &godevgowork.GomodReplaces{
				Gowork: goworkPath,
				On:     opts.on,
				Off:    opts.off,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return fmt.Errorf("failed to process go.work module replaces: %w", err)
			}

			for _, file := range op.UpdatedFiles {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), file); err != nil {
					return fmt.Errorf("failed to write output: %w", err)
				}
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&opts.on, "on", false, "Add local relative replace directives for workspace modules")
	cmd.Flags().BoolVar(&opts.off, "off", false, "Remove local relative replace directives for workspace modules")

	return cmd
}
