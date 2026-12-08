package tasks

import (
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

// Tidy runs `go mod tidy` inside the component directory.
func Tidy(r *execllel.Runner, comp string) {
	r.Cmd("id:tidy:"+comp, "go", "-C", comp, "mod", "tidy").MustWait()
}

// Lint runs `go vet ./...` inside the component directory.
func Lint(r *execllel.Runner, comp string) {
	r.Cmd("id:lint:"+comp, "go", "-C", comp, "vet", "./...").MustWait()
}

// Fmt runs `go fmt ./...` inside the component directory.
func Fmt(r *execllel.Runner, comp string) {
	r.Cmd("id:fmt:"+comp, "go", "-C", comp, "fmt", "./...").MustWait()
}

// Codegen runs `go generate ./...` inside the component directory.
func Codegen(r *execllel.Runner, comp string) {
	r.Cmd("id:codegen:"+comp, "go", "-C", comp, "generate", "./...").MustWait()
}

// TestUnit runs pure unit tests (`^TestUnit.*$`) inside the component directory.
func TestUnit(r *execllel.Runner, comp string) {
	r.Cmd("id:unit:"+comp, "go", "-C", comp, "test", "-run", "^TestUnit.*$", "./...").MustWait()
}

// TestWeb runs web / browser tests (`^TestWeb.*$`) inside the component directory.
func TestWeb(r *execllel.Runner, comp string) {
	r.Cmd("id:web:"+comp, "go", "-C", comp, "test", "-run", "^TestWeb.*$", "./...").MustWait()
}

// TestScript runs `./cmd_unit_test.sh all` inside the component directory.
func TestScript(r *execllel.Runner, comp string) {
	r.Push(r.Command("id:script:"+comp, "./cmd_unit_test.sh", "all").WithDir(comp)).MustWait()
}

// TestRemote runs remote cloud/API tests (`^TestRemote.*$`) inside the component directory.
func TestRemote(r *execllel.Runner, comp string) {
	r.Cmd("id:remote:"+comp, "go", "-C", comp, "test", "-run", "^TestRemote.*$", "./...").MustWait()
}

// WorkInit cleanly removes existing go.work files and generates a new go.work.
func WorkInit(r *execllel.Runner, repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}
	if len(compNames) == 0 {
		compNames = comps.Names()
	}

	_ = os.Remove(filepath.Join(repoDir, "go.work"))
	_ = os.Remove(filepath.Join(repoDir, "go.work.sum"))

	args := []string{"go", "work", "init"}
	for _, name := range compNames {
		args = append(args, "./"+name)
	}

	r.Push(r.Command("id:work-init", args...).WithDir(repoDir)).MustWait()
}
