// Package cmdgodev provides command-line interface definitions and commands for godev.
package cmdgodev

import (
	"context"
	"fmt"
	"os"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod"
	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork"
	"github.com/infinity6-ai/gox/godev/version"
	"github.com/spf13/cobra"
)

// Prepare initializes and returns the root cobra command for godev.
func Prepare(ctx context.Context) *cobra.Command {
	var rootCmd = &cobra.Command{
		Version: version.Version(),
		Use:     "godev",
		Short:   "godev developer tools",
	}

	rootCmd.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "Print the current version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(version.Version())
		},
	})

	cmdgofiles.Prepare(ctx, rootCmd)
	cmdgomod.Prepare(ctx, rootCmd)
	cmdgowork.Prepare(ctx, rootCmd)

	return rootCmd
}

// Execute executes the given root cobra command with the provided context and terminates the process on error.
func Execute(ctx context.Context, rootCmd *cobra.Command) {
	if err := rootCmd.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
