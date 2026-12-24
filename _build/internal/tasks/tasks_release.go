package tasks

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/execz"
	"github.com/infinity6-ai/execllel/shs/shsgit"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/infinity6-ai/gox/_build/internal/versioninc"
)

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
	r.Push(r.Command("id:unit:"+comp, "go", "-C", comp, "test", "-timeout=30s", "-race", "-run", "^TestUnit.*$", "./...").WithEnv(env...)).MustWait()
	r.Push(r.Command("id:web:"+comp, "go", "-C", comp, "test", "-timeout=30s", "-race", "-run", "^TestWeb.*$", "./...").WithEnv(env...)).MustWait()
	if comps.HasTestScript(repoDir, comp) {
		r.Push(r.Command("id:script:"+comp, "./cmd_unit_test.sh", "all").WithDir(comp).WithEnv(env...)).MustWait()
	}

	// 4. Commit locally if modified
	statusRes := execz.Cmd("git", "status", "-s", filepath.Join(comp, "go.mod"), filepath.Join(comp, "go.sum")).
		Dir(repoDir).
		CaptureStdoutOnly().
		Run()
	if statusRes.IsSuccess() && len(statusRes.StdoutString()) > 0 {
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
	statusRes := execz.Cmd("git", "status", "-s", "go.mod", "go.sum").
		Dir(repoDir).
		CaptureStdoutOnly().
		Run()
	if statusRes.IsSuccess() && len(statusRes.StdoutString()) > 0 {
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
		if execz.Cmd("git", "rev-parse", "-q", "--verify", "refs/tags/"+t).Dir(repoDir).Run().IsSuccess() {
			localTagsToDelete = append(localTagsToDelete, t)
		}
	}
	if len(localTagsToDelete) > 0 {
		args := append([]string{"tag", "-d"}, localTagsToDelete...)
		r.Cmd("id:drop-local", append([]string{"git"}, args...)...).MustWait()
	}

	// 3. Remote: discover existing tags on origin, and delete all matching tags in ONE command
	lsRes := execz.Cmd("git", "ls-remote", "--tags", "origin").Dir(repoDir).CaptureStdoutOnly().Run()
	if lsRes.IsSuccess() {
		remoteExisting := make(map[string]bool)
		lines := strings.Split(lsRes.StdoutString(), "\n")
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

// ReleasePush pushes branch HEAD and all 13 release tags (all components and root) for targetVersion to origin (no force).
func ReleasePush(r *execllel.Runner, repoDir string, targetVersion string) {
	if repoDir == "" {
		repoDir = "."
	}
	if targetVersion == "" {
		panic(fmt.Errorf("release version cannot be empty"))
	}

	// 1. Push branch HEAD to origin
	r.Push(r.Command("id:push-head", "git", "push", "origin", "HEAD").WithDir(repoDir)).MustWait()

	// 2. Construct list of all 13 tags using comps.Names() as single source of truth
	tags := make([]string, 0, len(comps.Names())+1)
	for _, comp := range comps.Names() {
		tags = append(tags, comp+"/"+targetVersion)
	}
	tags = append(tags, targetVersion)

	// 3. Push all tags in one single command (no force)
	args := append([]string{"git", "push", "origin"}, tags...)
	r.Push(r.Command("id:release-push", args...).WithDir(repoDir)).MustWait()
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

	var args []string
	if notFlag {
		args = append(args, "--not")
	}
	args = append(args, version)

	r.Push(shsgit.TagExists.Command(append([]string{"id:check-tag"}, args...)...).WithDir(repoDir)).MustWait()
}
