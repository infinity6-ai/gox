package tasks

import (
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/shs/shsgo"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

// WorkInit initializes or updates go.work containing . and all components, or validates against an active external go.work.
func WorkInit(r *execllel.Runner, repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}
	if len(compNames) == 0 {
		compNames = comps.Names()
	}

	workPath := filepath.Join(repoDir, "go.work")
	args := []string{"id:work-init", "--work", workPath, "--dir", repoDir, "."}
	for _, name := range compNames {
		args = append(args, "./"+name)
	}

	shsgo.WorkInit.Cmd(r, args...).MustWait()
}
