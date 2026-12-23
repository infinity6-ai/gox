package main

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/cmdflowz"
)

func main() {
	ctx := context.Background()
	rootCmd := cmdflowz.Prepare(ctx)
	cmdflowz.Execute(ctx, rootCmd)
}
