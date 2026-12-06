// Package cmdmonorepo provides the CLI command for managing monorepo local replace directives.
package cmdmonorepo

import (
	"context"
	"fmt"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

type monoRepoOptions struct {
	on  bool
	off bool
}

// Prepare registers the mono-repo command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for mono-repo.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &monoRepoOptions{}

	cmd := &cobra.Command{
		Use:   "mono-repo <dir>",
		Short: "Toggle local monorepo replace directives on or off",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (opts.on && opts.off) || (!opts.on && !opts.off) {
				return fmt.Errorf("must specify either --on or --off")
			}

			dir := strings.TrimSpace(args[0])
			if dir == "" {
				return fmt.Errorf("dir is required")
			}

			op := &godevgomod.MonoRepoReplace{
				Dir: dir,
				On:  opts.on,
				Off: opts.off,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return fmt.Errorf("failed to process monorepo replaces: %w", err)
			}

			for _, file := range op.UpdatedFiles {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), file); err != nil {
					return fmt.Errorf("failed to write output: %w", err)
				}
			}

			return nil
		},
	}

	cmd.Flags().BoolVar(&opts.on, "on", false, "Add local relative replace directives for monorepo dependencies")
	cmd.Flags().BoolVar(&opts.off, "off", false, "Remove local relative replace directives for monorepo dependencies")

	return cmd
}
