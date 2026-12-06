package main

import (
	"context"

	"github.com/infinity6-ai/gox/godev/cmdgodev"
)

func main() {
	ctx := context.Background()
	rootCmd := cmdgodev.Prepare(ctx)
	cmdgodev.Execute(ctx, rootCmd)
}
