package tasks

import (
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/must"
)

// CheckRoot runs unit tests for _build/internal/...
func CheckRoot(r *execllel.Runner, repoDir string) {
	if repoDir == "" {
		repoDir = "."
	}
	r.Push(r.Command("id:test:root", "go", "test", "-timeout=30s", "-race", "./_build/internal/...").WithDir(repoDir)).MustWait()
}

// CheckSource runs source code validations for a component:
// 1. godev gomod check cyclic-imports
// 2. godev gomod check no-replaces
// 3. go mod verify
func CheckSource(r *execllel.Runner, repoDir string, comp string) {
	if repoDir == "" {
		repoDir = "."
	}
	goModPath := filepath.Join(repoDir, comp, "go.mod")
	absGoMod, err := filepath.Abs(goModPath)
	must.Must(err)

	godevDir := filepath.Join(repoDir, "godev")
	compDir := filepath.Join(repoDir, comp)

	r.Cmd("id:cyclic:"+comp, "go", "-C", godevDir, "run", ".", "gomod", "check", "cyclic-imports", absGoMod)
	r.Cmd("id:no-replaces:"+comp, "go", "-C", godevDir, "run", ".", "gomod", "check", "no-replaces", absGoMod)
	r.Push(r.Command("id:verify:"+comp, "go", "mod", "verify").WithDir(compDir))
	r.MustWait()
}

// CheckUnit runs pure unit tests (`^TestUnit.*$`) inside the component directory.
func CheckUnit(r *execllel.Runner, comp string) {
	r.Cmd("id:unit:"+comp, "go", "-C", comp, "test", "-timeout=30s", "-race", "-run", "^TestUnit.*$", "./...").MustWait()
}

// CheckWeb runs web / browser tests (`^TestWeb.*$`) inside the component directory.
func CheckWeb(r *execllel.Runner, comp string) {
	r.Cmd("id:web:"+comp, "go", "-C", comp, "test", "-timeout=30s", "-race", "-run", "^TestWeb.*$", "./...").MustWait()
}

// CheckScript runs `./cmd_unit_test.sh all` inside the component directory.
func CheckScript(r *execllel.Runner, comp string) {
	r.Push(r.Command("id:script:"+comp, "./cmd_unit_test.sh", "all").WithDir(comp)).MustWait()
}

// CheckRemote runs remote cloud/API tests (`^TestRemote.*$`) inside the component directory.
func CheckRemote(r *execllel.Runner, comp string) {
	r.Cmd("id:remote:"+comp, "go", "-C", comp, "test", "-timeout=30s", "-run", "^TestRemote.*$", "./...").MustWait()
}
