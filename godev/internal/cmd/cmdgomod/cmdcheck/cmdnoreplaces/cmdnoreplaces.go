// Package cmdnoreplaces provides the CLI command for checking that no replace directives exist.
package cmdnoreplaces

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

// Prepare registers the no-replaces command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for no-replaces.
func NewCommand(ctx context.Context) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "no-replaces [dir|go.mod|-|go.work]",
		Short: "Fail if any replace directives exist in the target files",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				target = strings.TrimSpace(args[0])
			}

			var inputContent string
			if target == "-" {
				inputBytes, err := io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read from stdin: %w", err)
				}
				inputContent = string(inputBytes)
			}

			op := &godevgomod.CheckNoReplaces{
				Target:       target,
				InputContent: inputContent,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return err
			}

			return nil
		},
	}

	return cmd
}
