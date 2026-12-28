package builder

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/infinity6-ai/execllel/shs/shsgit"
	"github.com/infinity6-ai/execllel/shs/shsos"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/infinity6-ai/gox/_build/internal/tasks"
	"github.com/infinity6-ai/gox/_build/internal/versioninc"
)

// Register builds the entire monorepo pipeline DAG and mounts it onto the provided Hub.
func Register(hub *pipellel.Hub, repoDirOpt ...string) {
	repoDir := "."
	if len(repoDirOpt) > 0 && repoDirOpt[0] != "" {
		repoDir = repoDirOpt[0]
	}

	compGroup := pipellel.NewGroup("comp", "Component operations")

	var (
		allCompClean        []*pipellel.Pipe
		allCompTidy         []*pipellel.Pipe
		allCompLint         []*pipellel.Pipe
		allCompFmt          []*pipellel.Pipe
		allCompCodegen      []*pipellel.Pipe
		allCompUpdate       []*pipellel.Pipe
		allCompLocalRelease []*pipellel.Pipe
		allCompSourceTests  []*pipellel.Pipe
		allCompUnitTests    []*pipellel.Pipe
		allCompStdTests     []*pipellel.Pipe
		allCompRemoteTests  []*pipellel.Pipe

		updatePipes       = make(map[string]*pipellel.Pipe)
		localReleasePipes = make(map[string]*pipellel.Pipe)
	)

	// First pass: register update and local-release pipes for all components so dependencies can be wired
	for _, c := range comps.All() {
		comp := c.Name
		grp := compGroup.SubGroup(comp, comp+" component operations")

		uPipe := hub.PipeV("comp-"+comp+"-update", func(ctx context.Context, r *execllel.Runner) {
			tasks.Tidy(r, comp)
			tasks.Codegen(r, comp)
		}).WithGroup(grp).WithCmd("update").WithDesc("Update dependencies and generate code for " + comp)

		updatePipes[comp] = uPipe
		allCompUpdate = append(allCompUpdate, uPipe)

		var lrArgs []string
		lrPipe := hub.PipeV("comp-"+comp+"-local-release", func(ctx context.Context, r *execllel.Runner) {
			ver := versioninc.MustCurrentVersion(repoDir)
			if len(lrArgs) > 0 && lrArgs[0] != "" {
				ver = lrArgs[0]
			}
			tasks.LocalReleaseComp(r, repoDir, comp, ver)
		}).WithArgs(&lrArgs).WithGroup(grp).WithCmd("local-release").WithDesc("Update internal gox dependencies, tidy, and tag release locally for " + comp)

		localReleasePipes[comp] = lrPipe
		allCompLocalRelease = append(allCompLocalRelease, lrPipe)
	}

	// Wire inter-component update dependencies based on topological DAG
	for _, c := range comps.All() {
		uPipe := updatePipes[c.Name]
		for _, dep := range c.Deps {
			if depPipe, ok := updatePipes[dep]; ok {
				uPipe.DependsOn(depPipe)
			}
		}
	}

	// Wire component local-release dependencies sequentially in topological order.
	// Release operations modify git state (commit, tag, download), so components must execute
	// strictly sequentially to prevent concurrent git index.lock collisions and ensure a clean history.
	allComps := comps.All()
	for i, c := range allComps {
		lrPipe := localReleasePipes[c.Name]
		// Retain direct DAG dependencies for explicit dependency tracking
		for _, dep := range c.Deps {
			if depLrPipe, ok := localReleasePipes[dep]; ok {
				lrPipe.DependsOn(depLrPipe)
			}
		}
		// Also enforce strict sequential ordering across the topological list
		if i > 0 {
			prevComp := allComps[i-1]
			if prevLrPipe, ok := localReleasePipes[prevComp.Name]; ok {
				lrPipe.DependsOn(prevLrPipe)
			}
		}
	}

	// Root update target: orchestrates all component updates respecting topological DAG
	rootUpdate := hub.Pipes("update", allCompUpdate...).
		WithDesc("Update all components respecting topological DAG")

	// Root local-release target: depends on every component local-release, then tidies root and creates root version tag
	var rootLrArgs []string
	rootLocalRelease := hub.PipeV("local-release", func(ctx context.Context, r *execllel.Runner) {
		ver := versioninc.MustCurrentVersion(repoDir)
		if len(rootLrArgs) > 0 && rootLrArgs[0] != "" {
			ver = rootLrArgs[0]
		}
		tasks.LocalReleaseRoot(r, repoDir, ver)
	}).WithArgs(&rootLrArgs).DependsOn(allCompLocalRelease...).
		WithDesc("Perform full monorepo local release across all components and tag root version locally (no push)")

	// Second pass: register leaf and test pipes for each component
	for _, c := range comps.All() {
		comp := c.Name
		grp := compGroup.SubGroup(comp, comp+" component operations")
		uPipe := updatePipes[comp]

		// comp <name> clean
		cleanPipe := hub.PipeV("comp-"+comp+"-clean", func(ctx context.Context, r *execllel.Runner) {
			shsos.Clean.Cmd(r, "id:clean:"+comp, "-C", filepath.Join(repoDir, comp), "target").MustWait()
		}).WithGroup(grp).WithCmd("clean").WithDesc("Remove target directories for " + comp)
		allCompClean = append(allCompClean, cleanPipe)

		// comp <name> tidy
		tidyPipe := hub.PipeV("comp-"+comp+"-tidy", func(ctx context.Context, r *execllel.Runner) {
			tasks.Tidy(r, comp)
		}).WithGroup(grp).WithCmd("tidy").WithDesc("Run go mod tidy for " + comp)
		allCompTidy = append(allCompTidy, tidyPipe)

		// comp <name> lint
		lintPipe := hub.PipeV("comp-"+comp+"-lint", func(ctx context.Context, r *execllel.Runner) {
			tasks.Lint(r, comp)
		}).WithGroup(grp).WithCmd("lint").WithDesc("Run go vet for " + comp)
		allCompLint = append(allCompLint, lintPipe)

		// comp <name> fmt
		fmtPipe := hub.PipeV("comp-"+comp+"-fmt", func(ctx context.Context, r *execllel.Runner) {
			tasks.Fmt(r, comp)
		}).WithGroup(grp).WithCmd("fmt").WithDesc("Run go fmt for " + comp)
		allCompFmt = append(allCompFmt, fmtPipe)

		// comp <name> codegen
		codegenPipe := hub.PipeV("comp-"+comp+"-codegen", func(ctx context.Context, r *execllel.Runner) {
			tasks.Codegen(r, comp)
		}).WithGroup(grp).WithCmd("codegen").WithDesc("Run go generate for " + comp)
		allCompCodegen = append(allCompCodegen, codegenPipe)

		// comp <name> version
		hub.PipeV("comp-"+comp+"-version", func(ctx context.Context, r *execllel.Runner) {
			fmt.Println(versioninc.MustCurrentVersion(repoDir))
		}).WithGroup(grp).WithCmd("version").WithDesc("Print current version for " + comp)

		// Atomic tests for component:
		// 1. test-source
		tSource := hub.PipeV("comp-"+comp+"-test-source", func(ctx context.Context, r *execllel.Runner) {
			tasks.CheckSource(r, repoDir, comp)
		}).DependsOn(uPipe).WithGroup(grp).WithCmd("test-source").WithDesc("Run source checks (cyclic imports, no replaces, mod verify) for " + comp)
		allCompSourceTests = append(allCompSourceTests, tSource)

		// 2. test-unit
		tUnit := hub.PipeV("comp-"+comp+"-test-unit", func(ctx context.Context, r *execllel.Runner) {
			tasks.CheckUnit(r, comp)
		}).DependsOn(uPipe).WithGroup(grp).WithCmd("test-unit").WithDesc("Run unit tests for " + comp)
		allCompUnitTests = append(allCompUnitTests, tUnit)

		// 3. test-web
		tWeb := hub.PipeV("comp-"+comp+"-test-web", func(ctx context.Context, r *execllel.Runner) {
			tasks.CheckWeb(r, comp)
		}).DependsOn(uPipe).WithGroup(grp).WithCmd("test-web").WithDesc("Run web tests for " + comp)

		compStdTests := []*pipellel.Pipe{tSource, tUnit, tWeb}

		// 3. test-script (if cmd_unit_test.sh exists)
		if comps.HasTestScript(repoDir, comp) {
			tScript := hub.PipeV("comp-"+comp+"-test-script", func(ctx context.Context, r *execllel.Runner) {
				tasks.CheckScript(r, comp)
			}).DependsOn(uPipe).WithGroup(grp).WithCmd("test-script").WithDesc("Run CLI script tests for " + comp)
			compStdTests = append(compStdTests, tScript)
		}

		// 4. test-remote (STRICTLY ISOLATED: never included in std tests or root test)
		tRemote := hub.PipeV("comp-"+comp+"-test-remote", func(ctx context.Context, r *execllel.Runner) {
			tasks.CheckRemote(r, comp)
		}).DependsOn(uPipe).WithGroup(grp).WithCmd("test-remote").WithDesc("Run remote tests for " + comp + " (explicit target only)")
		allCompRemoteTests = append(allCompRemoteTests, tRemote)

		// comp <name> test (standard test aggregate for component)
		hub.Pipes("comp-"+comp+"-test", compStdTests...).
			WithGroup(grp).WithCmd("test").
			WithDesc("Run standard tests (unit, web, script) for " + comp)

		allCompStdTests = append(allCompStdTests, compStdTests...)

		// Benchmark targets (if Dockerfile.benchmark exists)
		if comps.HasBenchmark(repoDir, comp) {
			benchGrp := grp.SubGroup("benchmark", comp+" benchmark operations")

			// comp <name> benchmark update
			bUpdate := hub.PipeV("comp-"+comp+"-benchmark-update", func(ctx context.Context, r *execllel.Runner) {
				tasks.BenchmarkUpdate(r, repoDir, comp)
			}).WithGroup(benchGrp).WithCmd("update").WithDesc("Build benchmark Docker image and generate datasets for " + comp)

			// comp <name> benchmark run
			var benchRunArgs []string
			hub.PipeV("comp-"+comp+"-benchmark-run", func(ctx context.Context, r *execllel.Runner) {
				tasks.BenchmarkRun(r, repoDir, comp, benchRunArgs)
			}).WithArgs(&benchRunArgs).
				DependsOn(bUpdate).
				WithGroup(benchGrp).
				WithCmd("run").
				WithDesc("Execute containerized benchmark tests under resource limits for " + comp)
		}
	}

	// Root Level Targets:

	// root clean
	hub.PipeV("clean", func(ctx context.Context, r *execllel.Runner) {
		shsos.Clean.Cmd(r, "id:clean", "-C", repoDir, "target").MustWait()
	}).WithDesc("Recursively remove all target directories across all components")

	// root tidy, lint, fmt, codegen
	rootTidy := hub.PipeV("tidy-root", func(ctx context.Context, r *execllel.Runner) {
		tasks.Tidy(r, ".", repoDir)
	}).WithDesc("Run go mod tidy in root module")

	rootLint := hub.PipeV("lint-root", func(ctx context.Context, r *execllel.Runner) {
		tasks.Lint(r, ".", repoDir)
	}).WithDesc("Run go vet in root module")

	rootFmt := hub.PipeV("fmt-root", func(ctx context.Context, r *execllel.Runner) {
		tasks.Fmt(r, ".", repoDir)
	}).WithDesc("Run go fmt in root module")

	hub.Pipes("tidy", append([]*pipellel.Pipe{rootTidy}, allCompTidy...)...).
		WithDesc("Run go mod tidy across root and all components in parallel")

	hub.Pipes("lint", append([]*pipellel.Pipe{rootLint}, allCompLint...)...).
		WithDesc("Run go vet across root and all components in parallel")

	hub.Pipes("fmt", append([]*pipellel.Pipe{rootFmt}, allCompFmt...)...).
		WithDesc("Run go fmt across root and all components in parallel")

	hub.Pipes("codegen", allCompCodegen...).WithDesc("Run go generate across all components in parallel")

	// root work-init
	hub.PipeV("work-init", func(ctx context.Context, r *execllel.Runner) {
		tasks.WorkInit(r, repoDir)
	}).WithDesc("Cleanly initialize go.work containing . and all 13 monorepo components")

	// root version
	hub.PipeV("version", func(ctx context.Context, r *execllel.Runner) {
		fmt.Println(versioninc.MustCurrentVersion(repoDir))
	}).WithDesc("Print current monorepo version")

	// root version-inc
	hub.PipeV("version-inc", func(ctx context.Context, r *execllel.Runner) {
		tasks.VersionInc(repoDir)
	}).WithDesc("Increment patch version number in versionz and print new version")

	// root test-source: runs source checks across all components in parallel
	hub.Pipes("test-source", allCompSourceTests...).
		DependsOn(rootUpdate).
		WithDesc("Run source checks (cyclic imports, no replaces, mod verify) across all components in parallel")

	// root test-unit: runs pure unit tests across all components in parallel
	hub.Pipes("test-unit", allCompUnitTests...).
		DependsOn(rootUpdate).
		WithDesc("Run pure unit tests across all components in parallel")

	// root test: runs all standard tests after root update completes (excludes remote), including root _build tests
	rootTest := hub.PipeV("test-root", func(ctx context.Context, r *execllel.Runner) {
		tasks.CheckRoot(r, repoDir)
	}).WithDesc("Run unit tests for _build")

	hub.Pipes("test", append([]*pipellel.Pipe{rootTest}, allCompStdTests...)...).
		DependsOn(rootUpdate).
		WithDesc("Run all standard tests across root and all components in parallel (after update)")

	// root test-remote: runs remote tests across all components (EXPLICIT ONLY)
	hub.Pipes("test-remote", allCompRemoteTests...).
		DependsOn(rootUpdate).
		WithDesc("Run remote tests across all components (explicit target only)")

	// release group
	releaseGroup := pipellel.NewGroup("release", "Release management operations")

	var releaseExistsArgs []string
	hub.PipeV("release-exists", func(ctx context.Context, r *execllel.Runner) {
		ver := versioninc.MustCurrentVersion(repoDir)
		if len(releaseExistsArgs) > 0 && releaseExistsArgs[0] != "" {
			ver = releaseExistsArgs[0]
		}
		tasks.ReleaseExists(r, repoDir, ver, false)
	}).WithArgs(&releaseExistsArgs).
		WithGroup(releaseGroup).
		WithCmd("exists").
		WithDesc("Check if a release tag exists locally or on remote origin")

	var releaseNotExistsArgs []string
	hub.PipeV("release-not-exists", func(ctx context.Context, r *execllel.Runner) {
		ver := versioninc.MustCurrentVersion(repoDir)
		if len(releaseNotExistsArgs) > 0 && releaseNotExistsArgs[0] != "" {
			ver = releaseNotExistsArgs[0]
		}
		tasks.ReleaseExists(r, repoDir, ver, true)
	}).WithArgs(&releaseNotExistsArgs).
		WithGroup(releaseGroup).
		WithCmd("not-exists").
		WithDesc("Check if a release tag does NOT exist locally or on remote origin")

	var releaseDropArgs []string
	hub.PipeV("release-drop", func(ctx context.Context, r *execllel.Runner) {
		tasks.ReleaseDrop(r, repoDir, releaseDropArgs...)
	}).WithArgs(&releaseDropArgs, pipellelcmd.MinimumNArgs(1)).
		WithGroup(releaseGroup).
		WithCmd("drop").
		WithDesc("Delete release tags locally and on remote origin for all components and root (requires <version>...)")

	var releasePushArgs []string
	hub.PipeV("release-push", func(ctx context.Context, r *execllel.Runner) {
		ver := versioninc.MustCurrentVersion(repoDir)
		if len(releasePushArgs) > 0 && releasePushArgs[0] != "" {
			ver = releasePushArgs[0]
		}
		tasks.ReleasePush(r, repoDir, ver)
	}).WithArgs(&releasePushArgs).
		WithGroup(releaseGroup).
		WithCmd("push").
		WithDesc("Push branch HEAD and all 13 release tags for current version to origin (no force)")

	var releaseDoArgs []string
	hub.PipeV("release-do", func(ctx context.Context, r *execllel.Runner) {
		ver := versioninc.MustCurrentVersion(repoDir)
		if len(releaseDoArgs) > 0 && releaseDoArgs[0] != "" {
			ver = releaseDoArgs[0]
		}
		tasks.ReleasePush(r, repoDir, ver)
	}).WithArgs(&releaseDoArgs).
		DependsOn(rootLocalRelease).
		WithGroup(releaseGroup).
		WithCmd("do").
		WithDesc("Perform full monorepo release (clean check, local release in DAG order, tests, and push tags to origin)")

	// code group
	codeGroup := pipellel.NewGroup("code", "Codebase checks and operations")

	var codeIsCleanArgs []string
	hub.PipeV("code-is-clean", func(ctx context.Context, r *execllel.Runner) {
		tasks.CodeIsClean(r, repoDir, codeIsCleanArgs...)
	}).WithArgs(&codeIsCleanArgs).
		WithGroup(codeGroup).
		WithCmd("is-clean").
		WithDesc("Check if git working tree (or specified path) has uncommitted changes")

	// Release pre-flight gate: verify working tree is clean, synced with upstream, and tag does NOT already exist
	runReleaseCheck := func(ctx context.Context, r *execllel.Runner) {
		shsgit.PorcelainCheck.Cmd(r, "id:check-clean", "-C", repoDir).MustWait()
		shsgit.UpstreamCheck.Cmd(r, "id:check-upstream", "-C", repoDir).MustWait()
		ver := versioninc.MustCurrentVersion(repoDir)
		tasks.ReleaseExists(r, repoDir, ver, true)
	}

	releaseCheck := hub.PipeV("release-check", runReleaseCheck).
		WithDesc("Pre-flight release gate: verify clean tree, synced upstream, and tag does not exist")

	hub.PipeV("release-check-cmd", runReleaseCheck).
		WithGroup(releaseGroup).
		WithCmd("check").
		WithDesc("Pre-flight release gate: verify clean tree, synced upstream, and tag does not exist")

	if verLr, ok := localReleasePipes["versionz"]; ok {
		verLr.DependsOn(releaseCheck)
	}

	// dispatch: execute a command inside each component module directory in topological DAG order (requires -- <cmd> [args...])
	var dispatchExtraArgs []string
	dispatchValidator := func(args []string) error {
		if len(args) > 0 {
			return fmt.Errorf("dispatch requires '-- <command> [args...]': received %q before '--'", strings.Join(args, " "))
		}
		return nil
	}

	hub.PipeV("dispatch", func(ctx context.Context, r *execllel.Runner) {
		if len(dispatchExtraArgs) == 0 {
			panic(fmt.Errorf("command is required after '--': ./build.sh dispatch -- <cmd> [args...]"))
		}
		tasks.Dispatch(ctx, r, repoDir, dispatchExtraArgs...)
	}).WithArgs(nil, dispatchValidator).
		WithExtraArgs(&dispatchExtraArgs).
		WithDesc("Execute a command across all component module directories in topological DAG order (requires -- <cmd> [args...])")
}
