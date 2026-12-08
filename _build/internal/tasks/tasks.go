package tasks

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/infinity6-ai/gox/_build/internal/versioninc"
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

// CheckRoot runs unit tests for _build/internal/...
func CheckRoot(r *execllel.Runner, repoDir string) {
	if repoDir == "" {
		repoDir = "."
	}
	r.Push(r.Command("id:test:root", "go", "test", "./_build/internal/...").WithDir(repoDir)).MustWait()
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
	r.Cmd("id:unit:"+comp, "go", "-C", comp, "test", "-run", "^TestUnit.*$", "./...").MustWait()
}

// CheckWeb runs web / browser tests (`^TestWeb.*$`) inside the component directory.
func CheckWeb(r *execllel.Runner, comp string) {
	r.Cmd("id:web:"+comp, "go", "-C", comp, "test", "-run", "^TestWeb.*$", "./...").MustWait()
}

// CheckScript runs `./cmd_unit_test.sh all` inside the component directory.
func CheckScript(r *execllel.Runner, comp string) {
	r.Push(r.Command("id:script:"+comp, "./cmd_unit_test.sh", "all").WithDir(comp)).MustWait()
}

// CheckRemote runs remote cloud/API tests (`^TestRemote.*$`) inside the component directory.
func CheckRemote(r *execllel.Runner, comp string) {
	r.Cmd("id:remote:"+comp, "go", "-C", comp, "test", "-run", "^TestRemote.*$", "./...").MustWait()
}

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

// LocalReleaseComp performs a local release for a single component:
// 1. Sets internal gox dependency versions in comp/go.mod (if comp != "versionz")
// 2. Runs go mod tidy using LocalGitEnv
// 3. Commits locally if comp/go.mod or comp/go.sum is modified
// 4. Tags release locally: [comp]/[version] (does NOT push)
// 5. Warms local module cache via go mod download
func LocalReleaseComp(r *execllel.Runner, repoDir string, comp string, targetVersion string) {
	if repoDir == "" {
		repoDir = "."
	}

	tag := comp + "/" + targetVersion

	// 1. Update internal dependency versions in comp/go.mod (except versionz which has none)
	if comp != "versionz" {
		goModPath := filepath.Join(repoDir, comp, "go.mod")
		if _, err := os.Stat(goModPath); err == nil {
			absGoMod, _ := filepath.Abs(goModPath)
			godevDir := filepath.Join(repoDir, "godev")
			r.Cmd("id:set-ver:"+comp,
				"go", "-C", godevDir, "run", ".", "gomod", "dep", "set-version",
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", targetVersion,
				"-i", absGoMod,
			).MustWait()
		}
	}

	// 2. Run go mod tidy using local git redirection
	env := LocalGitEnv(repoDir)
	r.Push(r.Command("id:tidy:"+comp, "go", "-C", comp, "mod", "tidy").WithEnv(env...)).MustWait()

	// 3. Run component tests under GOWORK=off and LocalGitEnv
	r.Push(r.Command("id:unit:"+comp, "go", "-C", comp, "test", "-run", "^TestUnit.*$", "./...").WithEnv(env...)).MustWait()
	r.Push(r.Command("id:web:"+comp, "go", "-C", comp, "test", "-run", "^TestWeb.*$", "./...").WithEnv(env...)).MustWait()
	if comps.HasTestScript(repoDir, comp) {
		r.Push(r.Command("id:script:"+comp, "./cmd_unit_test.sh", "all").WithDir(comp).WithEnv(env...)).MustWait()
	}

	// 4. Commit locally if modified
	gitStatusCmd := exec.Command("git", "status", "-s", filepath.Join(comp, "go.mod"), filepath.Join(comp, "go.sum"))
	gitStatusCmd.Dir = repoDir
	out, err := gitStatusCmd.Output()
	if err == nil && len(strings.TrimSpace(string(out))) > 0 {
		r.Push(r.Command("id:commit:"+comp, "git", "add", filepath.Join(comp, "go.mod"), filepath.Join(comp, "go.sum")).WithDir(repoDir)).MustWait()
		r.Push(r.Command("id:commit:"+comp, "git", "commit", "-m", "release: "+tag).WithDir(repoDir)).MustWait()
	}

	// 5. Tag locally (do NOT push)
	r.Push(r.Command("id:tag:"+comp, "git", "tag", tag).WithDir(repoDir)).MustWait()

	// 6. Warm local module cache so downstream components resolve it instantly from .git
	modulePath := "github.com/infinity6-ai/gox/" + comp + "@" + targetVersion
	r.Push(r.Command("id:download:"+comp, "go", "mod", "download", modulePath).WithDir(repoDir).WithEnv(env...)).MustWait()
}

// LocalReleaseRoot performs the final local release at root:
// 1. Updates root go.mod dependency versions (defensive)
// 2. Runs root go mod tidy using LocalGitEnv
// 3. Commits root changes locally if modified
// 4. Tags release locally: [version] (does NOT push)
func LocalReleaseRoot(r *execllel.Runner, repoDir string, targetVersion string) {
	if repoDir == "" {
		repoDir = "."
	}

	// 1. Defensive set-version on root go.mod
	goModPath := filepath.Join(repoDir, "go.mod")
	if _, err := os.Stat(goModPath); err == nil {
		absGoMod, _ := filepath.Abs(goModPath)
		godevDir := filepath.Join(repoDir, "godev")
		r.Cmd("id:root-set-ver",
			"go", "-C", godevDir, "run", ".", "gomod", "dep", "set-version",
			"--prefix", "github.com/infinity6-ai/gox",
			"--target-version", targetVersion,
			"-i", absGoMod,
		).MustWait()
	}

	// 2. Root go mod tidy
	env := LocalGitEnv(repoDir)
	r.Push(r.Command("id:root-tidy", "go", "mod", "tidy").WithDir(repoDir).WithEnv(env...)).MustWait()

	// 3. Commit locally if modified
	gitStatusCmd := exec.Command("git", "status", "-s", "go.mod", "go.sum")
	gitStatusCmd.Dir = repoDir
	out, err := gitStatusCmd.Output()
	if err == nil && len(strings.TrimSpace(string(out))) > 0 {
		r.Push(r.Command("id:root-commit", "git", "add", "go.mod", "go.sum").WithDir(repoDir)).MustWait()
		r.Push(r.Command("id:root-commit", "git", "commit", "-m", "release: "+targetVersion).WithDir(repoDir)).MustWait()
	}

	// 4. Tag root release locally (do NOT push)
	r.Push(r.Command("id:root-tag", "git", "tag", targetVersion).WithDir(repoDir)).MustWait()
}

// ReleaseDrop deletes release tags for all components and root locally and on remote origin for one or more versions.
// Deletes all matching local tags in a single command, and all matching remote tags in a single command.
func ReleaseDrop(r *execllel.Runner, repoDir string, versions ...string) {
	if repoDir == "" {
		repoDir = "."
	}
	if len(versions) == 0 {
		panic(fmt.Errorf("at least one release version argument is required: ./build.sh release drop <version> [versions...]"))
	}

	// 1. Collect all target tags for the specified versions
	targetTagsSet := make(map[string]bool)
	var allTargetTags []string
	for _, ver := range versions {
		if ver == "" {
			continue
		}
		for _, comp := range comps.Names() {
			t := comp + "/" + ver
			if !targetTagsSet[t] {
				targetTagsSet[t] = true
				allTargetTags = append(allTargetTags, t)
			}
		}
		if !targetTagsSet[ver] {
			targetTagsSet[ver] = true
			allTargetTags = append(allTargetTags, ver)
		}
	}

	// 2. Local: delete all existing local tags in ONE command
	var localTagsToDelete []string
	for _, t := range allTargetTags {
		checkCmd := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/"+t)
		checkCmd.Dir = repoDir
		if err := checkCmd.Run(); err == nil {
			localTagsToDelete = append(localTagsToDelete, t)
		}
	}
	if len(localTagsToDelete) > 0 {
		args := append([]string{"tag", "-d"}, localTagsToDelete...)
		r.Cmd("id:drop-local", append([]string{"git"}, args...)...).MustWait()
	}

	// 3. Remote: discover existing tags on origin, and delete all matching tags in ONE command
	lsCmd := exec.Command("git", "ls-remote", "--tags", "origin")
	lsCmd.Dir = repoDir
	out, err := lsCmd.Output()
	if err == nil {
		remoteExisting := make(map[string]bool)
		lines := strings.Split(string(out), "\n")
		for _, line := range lines {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				ref := parts[1]
				ref = strings.TrimPrefix(ref, "refs/tags/")
				ref = strings.TrimSuffix(ref, "^{}")
				remoteExisting[ref] = true
			}
		}

		var remoteTagsToDelete []string
		for _, t := range allTargetTags {
			if remoteExisting[t] {
				remoteTagsToDelete = append(remoteTagsToDelete, t)
			}
		}

		if len(remoteTagsToDelete) > 0 {
			args := append([]string{"push", "origin", "--delete"}, remoteTagsToDelete...)
			r.Cmd("id:drop-remote", append([]string{"git"}, args...)...).MustWait()
		}
	}
}

// ReleasePush pushes all 13 release tags (all components and root) for targetVersion in one command (no force).
func ReleasePush(r *execllel.Runner, repoDir string, targetVersion string) {
	if targetVersion == "" {
		panic(fmt.Errorf("release version cannot be empty"))
	}

	// Construct list of all 13 tags using comps.Names() as single source of truth
	tags := make([]string, 0, len(comps.Names())+1)
	for _, comp := range comps.Names() {
		tags = append(tags, comp+"/"+targetVersion)
	}
	tags = append(tags, targetVersion)

	// Push all tags in one single command (no force)
	args := append([]string{"git", "push", "origin"}, tags...)
	r.Cmd("id:release-push", args...).MustWait()
}

// ReleaseExists checks if a release tag exists locally or on remote origin.
// If notFlag is true, it expects the tag NOT to exist (and panics if it already exists).
// If notFlag is false, it expects the tag to exist (and panics if it does not exist).
func ReleaseExists(r *execllel.Runner, repoDir string, version string, notFlag bool) {
	if repoDir == "" {
		repoDir = "."
	}
	if version == "" {
		version = versioninc.MustCurrentVersion(repoDir)
	}

	fmt.Printf("looking for release: %s\n", version)

	// Best-effort tag fetch from origin
	r.Cmd("id:fetch-tags", "git", "fetch", "--tags", "origin").WithIgnoreError().MustWait()

	// Check local tag via git rev-parse with WithIgnoreError
	tagJob := r.Cmd("id:check-tag", "git", "rev-parse", "-q", "--verify", "refs/tags/"+version).WithIgnoreError()
	_ = tagJob.Wait()

	exists := tagJob.Err() == nil
	if !exists {
		commitJob := r.Cmd("id:check-commit", "git", "rev-parse", "-q", "--verify", "refs/tags/"+version+"^{commit}").WithIgnoreError()
		_ = commitJob.Wait()
		exists = commitJob.Err() == nil
	}

	if notFlag {
		if exists {
			panic(fmt.Errorf("release tag already exists: %s", version))
		}
	} else {
		if !exists {
			panic(fmt.Errorf("release tag does not exist: %s", version))
		}
	}
}

// CodeIsClean checks if git working tree (or specified paths) has uncommitted changes.
func CodeIsClean(r *execllel.Runner, repoDir string, paths ...string) {
	if repoDir == "" {
		repoDir = "."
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

// Dispatch executes a command and arguments inside each component module directory
// in topological DAG order, respecting prerequisite module dependencies before downstream modules start.
func Dispatch(ctx context.Context, r *execllel.Runner, repoDir string, cmdAndArgs ...string) {
	if len(cmdAndArgs) == 0 {
		panic(fmt.Errorf("command is required: ./build.sh dispatch -- <cmd> [args...]"))
	}

	doneChans := make(map[string]chan struct{}, len(comps.All()))
	for _, c := range comps.All() {
		doneChans[c.Name] = make(chan struct{})
	}

	var wg sync.WaitGroup
	var (
		errMu    sync.Mutex
		firstErr error
	)

	for _, c := range comps.All() {
		wg.Add(1)
		go func(comp comps.Comp) {
			defer wg.Done()
			defer close(doneChans[comp.Name])

			// 1. Wait for all prerequisite dependencies to finish successfully
			for _, dep := range comp.Deps {
				select {
				case <-ctx.Done():
					return
				case <-doneChans[dep]:
					errMu.Lock()
					failed := firstErr != nil
					errMu.Unlock()
					if failed {
						return
					}
				}
			}

			errMu.Lock()
			aborted := firstErr != nil || ctx.Err() != nil
			errMu.Unlock()
			if aborted {
				return
			}

			// 2. Execute command inside this component directory
			compDir := filepath.Join(repoDir, comp.Name)
			cmdArgs := append([]string{"id:" + comp.Name}, cmdAndArgs...)
			job := r.Push(r.Command(cmdArgs[0], cmdArgs[1:]...).WithDir(compDir))
			if err := job.Wait(); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("dispatch failed in %s: %w", comp.Name, err)
				}
				errMu.Unlock()
			}
		}(c)
	}

	wg.Wait()
	if firstErr != nil {
		panic(firstErr)
	}
}
