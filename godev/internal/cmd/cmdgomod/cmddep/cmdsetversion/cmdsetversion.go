// Package cmdsetversion provides the CLI command for updating dependency versions in go.mod.
package cmdsetversion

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

type setVersionOptions struct {
	inplace       bool
	prefix        string
	targetVersion string
}

// Prepare registers the set-version command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for set-version.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &setVersionOptions{}

	cmd := &cobra.Command{
		Use:   "set-version <file|->",
		Short: "Update dependency versions in go.mod matching a prefix",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if opts.prefix == "" {
				return fmt.Errorf("--prefix is required")
			}
			if opts.targetVersion == "" {
				return fmt.Errorf("--target-version is required")
			}

			target := strings.TrimSpace(args[0])
			if target == "" {
				return fmt.Errorf("target file or \"-\" is required")
			}

			if target == "-" && opts.inplace {
				return fmt.Errorf("cannot use --inplace when reading from stdin (\"-\")")
			}

			var inputBytes []byte
			var fileMode os.FileMode = 0o644

			if target == "-" {
				var err error
				inputBytes, err = io.ReadAll(cmd.InOrStdin())
				if err != nil {
					return fmt.Errorf("failed to read from stdin: %w", err)
				}
			} else {
				info, err := os.Stat(target)
				if err != nil {
					return fmt.Errorf("failed to stat file %s: %w", target, err)
				}
				fileMode = info.Mode().Perm()

				inputBytes, err = os.ReadFile(target)
				if err != nil {
					return fmt.Errorf("failed to read file %s: %w", target, err)
				}
			}

			op := &godevgomod.DepSetVersion{
				InputContent:  string(inputBytes),
				Prefix:        opts.prefix,
				TargetVersion: opts.targetVersion,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return fmt.Errorf("failed to update module versions: %w", err)
			}

			if opts.inplace {
				if err := os.WriteFile(target, []byte(op.OutputContent), fileMode); err != nil {
					return fmt.Errorf("failed to write file %s: %w", target, err)
				}
				return nil
			}

			if _, err := fmt.Fprint(cmd.OutOrStdout(), op.OutputContent); err != nil {
				return fmt.Errorf("failed to write output: %w", err)
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&opts.inplace, "inplace", "i", false, "Write modified content in-place to the target file")
	cmd.Flags().StringVarP(&opts.prefix, "prefix", "p", "", "Module prefix to match dependencies")
	cmd.Flags().StringVarP(&opts.targetVersion, "target-version", "t", "", "Target version to set for matching dependencies")

	_ = cmd.MarkFlagRequired("prefix")
	_ = cmd.MarkFlagRequired("target-version")

	return cmd
}
