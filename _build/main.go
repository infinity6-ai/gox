package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/infinity6-ai/execllel/procs"

	"github.com/infinity6-ai/gox/_build/internal/builder"
	"github.com/infinity6-ai/gox/_build/internal/vprocs"
)

func formatError(err error) string {
	lines := strings.Split(err.Error(), "\n")
	seen := make(map[string]bool)
	var unique []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if idx := strings.Index(l, "command "); idx != -1 {
			l = l[idx:]
		}
		if l != "" && !seen[l] {
			seen[l] = true
			unique = append(unique, l)
		}
	}
	if len(unique) == 0 {
		return err.Error()
	}
	return "Error: " + strings.Join(unique, "\n")
}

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
	cmd.SilenceErrors = true

	if err := cmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, formatError(err))
		os.Exit(1)
	}
}
