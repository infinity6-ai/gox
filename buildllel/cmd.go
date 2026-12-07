package main

import (
	"fmt"
	"strings"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/spf13/cobra"
)

// NewRootCmd builds the Cobra command tree for buildllel.
func NewRootCmd(hub *pipellel.Hub, comps []Component, rootDir string) *cobra.Command {
	var maxProcs int
	var color string
	var failFast bool

	rootCmd := &cobra.Command{
		Use:   "buildllel",
		Short: "High-performance parallel build and test runner for gox using pipellel",
		Long: `buildllel orchestrates modular tasks (test, codegen, fmt, clean, etc.) across 
all gox components using a concurrent DAG (Directed Acyclic Graph) executor powered by pipellel.`,
	}

	rootCmd.PersistentFlags().IntVarP(&maxProcs, "max-procs", "j", 0, "Maximum number of parallel processes (default: host CPUs)")
	rootCmd.PersistentFlags().StringVar(&color, "color", "auto", "Configure color output (auto, always, never)")
	rootCmd.PersistentFlags().BoolVar(&failFast, "fast-fail", false, "Abort execution of remaining pipelines if a step fails")

	runTarget := func(cmd *cobra.Command, target string) error {
		var colorOpt *bool
		switch strings.ToLower(color) {
		case "always", "true", "1":
			enabled := true
			colorOpt = &enabled
		case "never", "false", "0":
			disabled := false
			colorOpt = &disabled
		}

		opts := pipellel.Options{
			Target:   target,
			FailFast: failFast,
			Options: execllel.Options{
				MaxConcurrency: maxProcs,
				PrefixedOutput: true,
				Color:          colorOpt,
			},
		}

		return hub.Run(cmd.Context(), opts)
	}

	// 1. Register main action commands (test, fmt, clean, codegen, etc.)
	actions := DefaultActions()
	for _, act := range actions {
		actionName := act.Name
		desc := act.Description

		actionCmd := &cobra.Command{
			Use:   actionName + " [components...]",
			Short: desc,
			RunE: func(cmd *cobra.Command, args []string) error {
				defer execllel.CatchAndExit()

				// If no specific components specified, run the composite pipeline
				if len(args) == 0 {
					return runTarget(cmd, actionName)
				}

				// Run specified components in sequence or ad-hoc
				for _, compArg := range args {
					target := fmt.Sprintf("%s:%s", actionName, compArg)
					if _, ok := hub.Get(target); !ok {
						return fmt.Errorf("unknown pipeline target: %s (component %s)", target, compArg)
					}
					if err := runTarget(cmd, target); err != nil {
						return err
					}
				}
				return nil
			},
		}

		rootCmd.AddCommand(actionCmd)
	}

	// 2. Register all individual component pipes directly (e.g. buildllel test:commonz)
	for _, pipe := range hub.All() {
		targetName := pipe.Name
		// Only add if not already a top-level action command
		foundCmd, _, _ := rootCmd.Find([]string{targetName})
		if foundCmd == nil || foundCmd == rootCmd {
			pipeCmd := &cobra.Command{
				Use:   targetName,
				Short: pipe.Description,
				RunE: func(cmd *cobra.Command, args []string) error {
					defer execllel.CatchAndExit()
					return runTarget(cmd, targetName)
				},
			}
			if len(pipe.Deps) > 0 {
				pipeCmd.Long = pipe.Description + "\n\nRequires: " + strings.Join(pipe.Deps, ", ")
			}
			rootCmd.AddCommand(pipeCmd)
		}
	}

	// 3. Register "graph" / "dag" command to inspect parallel execution waves
	graphCmd := &cobra.Command{
		Use:   "graph",
		Short: "Display the component dependency graph and parallel execution waves",
		RunE: func(cmd *cobra.Command, args []string) error {
			waves, err := ComputeWaves(comps)
			if err != nil {
				return fmt.Errorf("failed to compute execution waves: %w", err)
			}

			out := cmd.OutOrStdout()
			fmt.Fprintln(out, "================================================================================")
			fmt.Fprintln(out, " gox Parallel Execution Dependency Graph (pipellel)")
			fmt.Fprintln(out, "================================================================================")
			for level, wave := range waves {
				fmt.Fprintf(out, "\nTier %d (%d components running concurrently):\n", level, len(wave))
				for _, c := range wave {
					depsStr := "none"
					if len(c.Deps) > 0 {
						depsStr = strings.Join(c.Deps, ", ")
					}
					fmt.Fprintf(out, "  • %-12s [Prerequisites: %s]\n", c.Name, depsStr)
				}
			}
			fmt.Fprintln(out, "\n================================================================================")
			return nil
		},
	}
	rootCmd.AddCommand(graphCmd)

	return rootCmd
}
