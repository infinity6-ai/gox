//go:build !testcover

package cmdexecllel

import (
	"context"
	"fmt"
	"os"

	"github.com/infinity6-ai/gox/execllel/internal/cmd/run"
	"github.com/infinity6-ai/gox/versionz/version"
	"github.com/spf13/cobra"
)

func Prepare(ctx context.Context) *cobra.Command {
	var rootCmd = &cobra.Command{
		Version: version.Version(),
		Use:     "execllel",
		Short:   "execllel",
	}

	rootCmd.AddCommand(&cobra.Command{
		Use: "version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "%s\n", version.Version())
		},
	})

	run.Prepare(ctx, rootCmd)

	return rootCmd
}

func Execute(ctx context.Context, rootCmd *cobra.Command) {
        if err := rootCmd.ExecuteContext(ctx); err != nil {
                fmt.Fprintln(os.Stderr, err)
                os.Exit(1)
        }
}
