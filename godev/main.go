package main

import (
	"context"

	"github.com/infinity6-ai/execllel/procs"
	"github.com/infinity6-ai/gox/godev/cmdgodev"
	_ "github.com/infinity6-ai/gox/godev/shgodev"
)

func main() {
	if procs.Init() {
		return
	}
	ctx := context.Background()
	rootCmd := cmdgodev.Prepare(ctx)
	cmdgodev.Execute(ctx, rootCmd)
}
