package tasks

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/execllel/shs/shsgit"
)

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

// CodeIsClean checks if git working tree (or specified paths) has uncommitted changes.
func CodeIsClean(r *execllel.Runner, repoDir string, paths ...string) {
	if repoDir == "" {
		repoDir = "."
	}

	if len(paths) == 0 {
		r.Push(shsgit.PorcelainCheck.Command("id:check-clean", "-C", repoDir)).MustWait()
		return
	}

	args := append([]string{"status", "-s"}, paths...)
	cmd := exec.Command("git", args...)
	cmd.Dir = repoDir
	out, err := cmd.CombinedOutput()
	must.Must(err)

	status := strings.TrimSpace(string(out))
	if status != "" {
		fmt.Fprintln(os.Stderr, "error: working tree is dirty:")
		fmt.Fprintln(os.Stderr, status)
		panic(fmt.Errorf("working tree is dirty:\n%s", status))
	}
	fmt.Println("working tree is clean")
}
