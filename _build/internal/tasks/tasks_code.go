package tasks

import (
	"github.com/infinity6-ai/execllel/execllel"
)

// Tidy runs `go mod tidy` inside the component directory (or root if comp is ".").
func Tidy(r *execllel.Runner, comp string, repoDirOpt ...string) {
	if comp == "." || comp == "" {
		repoDir := "."
		if len(repoDirOpt) > 0 && repoDirOpt[0] != "" {
			repoDir = repoDirOpt[0]
		}
		r.Push(r.Command("id:tidy:root", "go", "mod", "tidy").WithDir(repoDir).WithEnv(LocalGitEnv(repoDir)...)).MustWait()
		return
	}
	r.Cmd("id:tidy:"+comp, "go", "-C", comp, "mod", "tidy").MustWait()
}

// Lint runs `go vet` inside the component directory (or _build packages for root).
func Lint(r *execllel.Runner, comp string, repoDirOpt ...string) {
	if comp == "." || comp == "" {
		repoDir := "."
		if len(repoDirOpt) > 0 && repoDirOpt[0] != "" {
			repoDir = repoDirOpt[0]
		}
		r.Push(r.Command("id:lint:root", "go", "vet", "./_build", "./_build/internal/...").WithDir(repoDir)).MustWait()
		return
	}
	r.Cmd("id:lint:"+comp, "go", "-C", comp, "vet", "./...").MustWait()
}

// Fmt runs `go fmt` inside the component directory (or gofmt for root).
func Fmt(r *execllel.Runner, comp string, repoDirOpt ...string) {
	if comp == "." || comp == "" {
		repoDir := "."
		if len(repoDirOpt) > 0 && repoDirOpt[0] != "" {
			repoDir = repoDirOpt[0]
		}
		r.Push(r.Command("id:fmt:root", "gofmt", "-w", "_build", "tools.go").WithDir(repoDir)).MustWait()
		return
	}
	r.Cmd("id:fmt:"+comp, "go", "-C", comp, "fmt", "./...").MustWait()
}

// Codegen runs `go generate ./...` inside the component directory.
func Codegen(r *execllel.Runner, comp string) {
	r.Cmd("id:codegen:"+comp, "go", "-C", comp, "generate", "./...").MustWait()
}
