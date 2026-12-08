package vprocs

import (
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/execllel/procs"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

var (
	// CleanProc is the virtual proc for cleaning build artifacts across components.
	CleanProc = procs.NewV("clean.llel", func() {
		var args []string
		if len(os.Args) > 1 {
			args = os.Args[1:]
		}
		Clean(".", args...)
	})
)

// Register ensures virtual procs are initialized and registered.
func Register() {
	_ = CleanProc
}

// Clean removes target and bin directories.
// If compNames are provided, only those components are cleaned.
// If no compNames are provided (or if "all" is passed), root and all 12 components are cleaned.
func Clean(repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}

	targets := make([]string, 0)
	isAll := len(compNames) == 0 || (len(compNames) == 1 && (compNames[0] == "all" || compNames[0] == ""))

	if isAll {
		targets = append(targets, filepath.Join(repoDir, "target"))
		targets = append(targets, filepath.Join(repoDir, "bin"))
		for _, name := range comps.Names() {
			targets = append(targets, filepath.Join(repoDir, name, "target"))
			targets = append(targets, filepath.Join(repoDir, name, "bin"))
		}
	} else {
		for _, name := range compNames {
			targets = append(targets, filepath.Join(repoDir, name, "target"))
			targets = append(targets, filepath.Join(repoDir, name, "bin"))
		}
	}

	for _, dir := range targets {
		if _, err := os.Stat(dir); err == nil {
			must.Must(os.RemoveAll(dir))
		}
	}
}
