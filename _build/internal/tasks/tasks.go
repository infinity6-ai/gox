package tasks

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/infinity6-ai/gox/_build/internal/versioninc"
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

// VersionInc increments the patch version number directly in versionz/version/version.go and prints the new version.
func VersionInc(repoDir string) string {
	if repoDir == "" {
		repoDir = "."
	}
	filePath := filepath.Join(repoDir, "versionz", "version", "version.go")
	newVer := must.Must1(versioninc.IncrementFile(filePath))
	fmt.Println(newVer)
	return newVer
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

// LocalGitEnv returns environment variables redirecting Go module fetches to the local git repo.
func LocalGitEnv(repoDir string) []string {
	absRepoDir, err := filepath.Abs(repoDir)
	if err != nil {
		absRepoDir = repoDir
	}
	return []string{
		"GOWORK=off",
		"GOPROXY=direct",
		"GOPRIVATE=github.com/infinity6-ai/gox/*",
		"GONOSUMDB=github.com/infinity6-ai/gox/*",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=url." + absRepoDir + "/.git.insteadOf",
		"GIT_CONFIG_VALUE_0=https://github.com/infinity6-ai/gox",
	}
}

// GoxUpdate updates internal dependency versions in comp/go.mod and runs go mod tidy locally.
func GoxUpdate(r *execllel.Runner, repoDir string, comp string, targetVersion string) {
	if repoDir == "" {
		repoDir = "."
	}

	goModPath := filepath.Join(repoDir, comp, "go.mod")
	if _, err := os.Stat(goModPath); err != nil {
		return
	}

	// 1. If not versionz, update internal dependencies using godev set-version
	if comp != "versionz" {
		r.Cmd("id:gox-update:"+comp,
			"go", "run", "./godev", "gomod", "dep", "set-version",
			"--prefix", "github.com/infinity6-ai/gox",
			"--target-version", targetVersion,
			"-i", filepath.Join(repoDir, comp, "go.mod"),
		).MustWait()
	}

	// 2. Run go mod tidy using local git redirection
	env := LocalGitEnv(repoDir)
	r.Push(r.Command("id:gox-tidy:"+comp, "go", "-C", comp, "mod", "tidy").WithEnv(env...)).MustWait()
}
