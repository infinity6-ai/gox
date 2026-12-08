package main

import (
	"os"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/infinity6-ai/execllel/procs"

	"github.com/infinity6-ai/gox/_build/internal/builder"
	"github.com/infinity6-ai/gox/_build/internal/vprocs"
)

func main() {
	// 1. Anti-recursion guard and virtual proc dispatcher (must be first statement)
	if procs.Init() {
		return
	}
	defer execllel.CatchAndExit()

	// 2. Register virtual procs
	vprocs.Register()

	// 3. Assemble task pipeline DAG
	hub := pipellel.NewHub()
	builder.Register(hub)

	// 4. Generate Cobra CLI
	cmd := pipellelcmd.New(hub, pipellelcmd.Options{
		Use:   "buildv2",
		Short: "Gox monorepo build tool and task orchestrator",
	})
	cmd.SilenceUsage = true

	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
