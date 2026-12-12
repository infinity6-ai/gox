package tasks

import (
	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/shs/shsgo"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

// WorkInit cleanly removes existing go.work files and generates a new go.work containing . and all components.
func WorkInit(r *execllel.Runner, repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}
	
	var modules []string
	if len(compNames) == 0 {
		modules = append([]string{"."}, comps.Names()...)
	} else {
		modules = append([]string{"."}, compNames...)
	}

	args := []string{"--dir", repoDir, "--recreate"}
	args = append(args, modules...)

	r.Push(r.Command(shsgo.WorkInit.Name, args...)).MustWait()
}
