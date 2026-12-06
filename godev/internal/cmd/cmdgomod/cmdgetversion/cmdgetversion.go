// Package cmdgetversion provides the CLI command for retrieving unique dependency versions from go.mod by prefix.
package cmdgetversion

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/spf13/cobra"
)

type getVersionOptions struct {
	prefix string
}

// Prepare registers the get-version command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for get-version.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &getVersionOptions{}

	cmd := &cobra.Command{
		Use:   "get-version <file|->",
		Short: "Get unique dependency versions in go.mod matching a prefix",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.prefix == "" {
				return fmt.Errorf("--prefix is required")
			}

			target := strings.TrimSpace(args[0])
			if target == "" {
				return fmt.Errorf("target file or \"-\" is required")
			}

			var inputBytes []byte
			if target == "-" {
				var err error
				inputBytes, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read from stdin: %w", err)
				}
			} else {
				var err error
				inputBytes, err = os.ReadFile(target)
				if err != nil {
					return fmt.Errorf("failed to read file %s: %w", target, err)
				}
			}

			op := &godevgomod.DepGetVersion{
				InputContent: string(inputBytes),
				Prefix:       opts.prefix,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return fmt.Errorf("failed to get module versions: %w", err)
			}

			if op.OutputContent != "" {
				if _, err := fmt.Fprintln(cmd.OutOrStdout(), op.OutputContent); err != nil {
					return fmt.Errorf("failed to write output: %w", err)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&opts.prefix, "prefix", "p", "", "Module prefix to match dependencies")
	_ = cmd.MarkFlagRequired("prefix")

	return cmd
}
