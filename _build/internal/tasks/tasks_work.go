package tasks

import (
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

// WorkInit cleanly removes existing go.work files and generates a new go.work containing . and all components.
func WorkInit(r *execllel.Runner, repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}
	if len(compNames) == 0 {
		compNames = comps.Names()
	}

	_ = os.Remove(filepath.Join(repoDir, "go.work"))
	_ = os.Remove(filepath.Join(repoDir, "go.work.sum"))

	args := []string{"go", "work", "init", "."}
	for _, name := range compNames {
		args = append(args, "./"+name)
	}

	r.Push(r.Command("id:work-init", args...).WithDir(repoDir).WithEnv("GOWORK=off")).MustWait()
}
