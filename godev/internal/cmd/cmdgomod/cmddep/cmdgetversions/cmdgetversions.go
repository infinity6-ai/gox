// Package cmdgetversions provides the CLI command for retrieving dependency versions from go.mod in TSV format.
package cmdgetversions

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

type getVersionsOptions struct {
	prefix   string
	direct   bool
	indirect bool
}

// Prepare registers the get-versions command under the given parent command.
func Prepare(ctx context.Context, parentCmd *cobra.Command) *cobra.Command {
	cmd := NewCommand(ctx)
	parentCmd.AddCommand(cmd)
	return cmd
}

// NewCommand creates and returns a new cobra.Command for get-versions.
func NewCommand(ctx context.Context) *cobra.Command {
	opts := &getVersionsOptions{}

	cmd := &cobra.Command{
		Use:   "get-versions <file|->",
		Short: "Get dependency versions from go.mod in TSV format",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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

			op := &godevgomod.DepGetVersions{
				InputContent: string(inputBytes),
				Prefix:       opts.prefix,
				Direct:       opts.direct,
				Indirect:     opts.indirect,
			}

			if _, err := godevop.Execute(cmd.Context(), op); err != nil {
				return fmt.Errorf("failed to get module versions: %w", err)
			}

			for _, dep := range op.Dependencies {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%t\n", dep.Module, dep.Version, dep.Direct); err != nil {
					return fmt.Errorf("failed to write output: %w", err)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVarP(&opts.prefix, "prefix", "p", "", "Module prefix to match dependencies (optional)")
	cmd.Flags().BoolVar(&opts.direct, "direct", false, "Include only direct dependencies (optional)")
	cmd.Flags().BoolVar(&opts.indirect, "indirect", false, "Include only indirect dependencies (optional)")

	return cmd
}
