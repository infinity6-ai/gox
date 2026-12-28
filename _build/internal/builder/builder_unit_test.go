package builder_test

import . "github.com/infinity6-ai/gox/_build/internal/builder"

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/stretchr/testify/require"
)

// repoRoot resolves the repository root relative to this test file.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	return root
}

func TestUnitBuilderRegistration(t *testing.T) {
	root := repoRoot(t)
	hub := pipellel.NewHub()
	Register(hub, root)

	rootTargets := []string{
		"clean", "tidy", "lint", "fmt", "codegen",
		"update", "local-release", "work-init", "version", "version-inc", "test", "test-source", "test-unit", "test-remote", "dispatch",
		"tidy-root", "lint-root", "fmt-root", "test-root",
	}

	for _, target := range rootTargets {
		p, exists := hub.Get(target)
		require.True(t, exists, "missing root target: %s", target)
		require.Nil(t, p.Group, "root target %s should not have a group", target)
	}
}

func TestUnitBuilderComponentPipes(t *testing.T) {
	root := repoRoot(t)
	hub := pipellel.NewHub()
	Register(hub, root)

	for _, c := range comps.All() {
		comp := c.Name
		expectedPipes := []string{
			"comp-" + comp + "-clean",
			"comp-" + comp + "-tidy",
			"comp-" + comp + "-lint",
			"comp-" + comp + "-fmt",
			"comp-" + comp + "-codegen",
			"comp-" + comp + "-version",
			"comp-" + comp + "-update",
			"comp-" + comp + "-local-release",
			"comp-" + comp + "-test-source",
			"comp-" + comp + "-test-unit",
			"comp-" + comp + "-test-web",
			"comp-" + comp + "-test-remote",
			"comp-" + comp + "-test",
		}

		for _, pipeName := range expectedPipes {
			p, exists := hub.Get(pipeName)
			require.True(t, exists, "missing pipe: %s", pipeName)
			require.NotNil(t, p.Group, "pipe %s must have a group", pipeName)
			require.Equal(t, comp, p.Group.Name)
		}
	}

	// Script tests exist only for components that have cmd_unit_test.sh
	_, cryptzHasScript := hub.Get("comp-cryptz-test-script")
	require.True(t, cryptzHasScript, "expected cryptz to have test-script")

	_, brwjszHasScript := hub.Get("comp-brwjsz-test-script")
	require.True(t, brwjszHasScript, "expected brwjsz to have test-script")

	_, versionzHasScript := hub.Get("comp-versionz-test-script")
	require.False(t, versionzHasScript, "versionz should not have test-script")

	// Benchmark pipes exist only for components that have Dockerfile.benchmark
	_, flowzHasBenchUpdate := hub.Get("comp-flowz-benchmark-update")
	require.True(t, flowzHasBenchUpdate, "expected flowz to have benchmark-update")

	_, flowzHasBenchRun := hub.Get("comp-flowz-benchmark-run")
	require.True(t, flowzHasBenchRun, "expected flowz to have benchmark-run")

	_, commonzHasBenchUpdate := hub.Get("comp-commonz-benchmark-update")
	require.False(t, commonzHasBenchUpdate, "commonz should not have benchmark-update")
}

func TestUnitBuilderDAGDependencies(t *testing.T) {
	root := repoRoot(t)
	hub := pipellel.NewHub()
	Register(hub, root)

	// flowz benchmark-run depends on flowz benchmark-update
	flowzBenchRun, ok := hub.Get("comp-flowz-benchmark-run")
	require.True(t, ok)
	require.Contains(t, flowzBenchRun.Deps, "comp-flowz-benchmark-update")

	// commonz update depends on versionz update
	commonzUpdate, ok := hub.Get("comp-commonz-update")
	require.True(t, ok)
	require.Contains(t, commonzUpdate.Deps, "comp-versionz-update")

	// commonz local-release depends on versionz local-release
	commonzLocalRelease, ok := hub.Get("comp-commonz-local-release")
	require.True(t, ok)
	require.Contains(t, commonzLocalRelease.Deps, "comp-versionz-local-release")

	// storez update depends on commonz and cryptz updates
	storezUpdate, ok := hub.Get("comp-storez-update")
	require.True(t, ok)
	require.Contains(t, storezUpdate.Deps, "comp-commonz-update")
	require.Contains(t, storezUpdate.Deps, "comp-cryptz-update")

	// storez local-release depends on commonz and cryptz local-releases
	storezLocalRelease, ok := hub.Get("comp-storez-local-release")
	require.True(t, ok)
	require.Contains(t, storezLocalRelease.Deps, "comp-commonz-local-release")
	require.Contains(t, storezLocalRelease.Deps, "comp-cryptz-local-release")

	// Component unit tests depend on component update
	commonzTestUnit, ok := hub.Get("comp-commonz-test-unit")
	require.True(t, ok)
	require.Contains(t, commonzTestUnit.Deps, "comp-commonz-update")

	// Root test depends on root update
	rootTest, ok := hub.Get("test")
	require.True(t, ok)
	require.Contains(t, rootTest.Deps, "update")

	// Root local-release depends on component local-releases
	rootLocalRelease, ok := hub.Get("local-release")
	require.True(t, ok)
	require.Contains(t, rootLocalRelease.Deps, "comp-versionz-local-release")
	require.Contains(t, rootLocalRelease.Deps, "comp-commonz-local-release")
	require.Contains(t, rootLocalRelease.Deps, "comp-brwjsz-local-release")

	// Release pre-flight gate: verify working tree is clean first, then run test suite
	releaseCheck, ok := hub.Get("release-check")
	require.True(t, ok)
	require.NotNil(t, releaseCheck)

	versionzLocalRelease, ok := hub.Get("comp-versionz-local-release")
	require.True(t, ok)
	require.Contains(t, versionzLocalRelease.Deps, "release-check", "versionz local release must require release-check preflight")

	// Release do depends on local-release
	releaseDo, ok := hub.Get("release-do")
	require.True(t, ok)
	require.Contains(t, releaseDo.Deps, "local-release", "release-do must depend on local-release")
}

func TestUnitBuilderRemoteTestIsolation(t *testing.T) {
	root := repoRoot(t)
	hub := pipellel.NewHub()
	Register(hub, root)

	// Verify root test does NOT contain test-remote anywhere in its deps
	rootTest, ok := hub.Get("test")
	require.True(t, ok)
	require.False(t, slices.Contains(rootTest.Deps, "test-remote"), "root test must never depend on test-remote")

	for _, depName := range rootTest.Deps {
		require.False(t, slices.Contains([]string{"test-remote", "comp-*-test-remote"}, depName))
	}

	// Verify no component standard test depends on test-remote
	for _, c := range comps.All() {
		comp := c.Name
		compTest, ok := hub.Get("comp-" + comp + "-test")
		require.True(t, ok)
		require.False(t, slices.Contains(compTest.Deps, "comp-"+comp+"-test-remote"),
			"%s standard test must never depend on test-remote", comp)
	}
}

func TestUnitBuilderCobraMount(t *testing.T) {
	root := repoRoot(t)
	hub := pipellel.NewHub()
	Register(hub, root)

	cmd := pipellelcmd.New(hub, pipellelcmd.Options{
		Use:   "build",
		Short: "Gox monorepo build tool",
	})
	require.NotNil(t, cmd)

	subCmdNames := make([]string, 0)
	for _, sc := range cmd.Commands() {
		subCmdNames = append(subCmdNames, sc.Name())
	}

	require.Contains(t, subCmdNames, "clean")
	require.Contains(t, subCmdNames, "tidy")
	require.Contains(t, subCmdNames, "lint")
	require.Contains(t, subCmdNames, "fmt")
	require.Contains(t, subCmdNames, "codegen")
	require.Contains(t, subCmdNames, "update")
	require.Contains(t, subCmdNames, "local-release")
	require.Contains(t, subCmdNames, "test")
	require.Contains(t, subCmdNames, "test-remote")
	require.Contains(t, subCmdNames, "work-init")
	require.Contains(t, subCmdNames, "version")
	require.Contains(t, subCmdNames, "version-inc")
	require.Contains(t, subCmdNames, "comp")
	require.Contains(t, subCmdNames, "release")
	require.Contains(t, subCmdNames, "code")

	// Find "code is-clean" subcommand
	codeIsCleanCmd, _, err := cmd.Find([]string{"code", "is-clean"})
	require.NoError(t, err)
	require.NotNil(t, codeIsCleanCmd)
	require.Equal(t, "is-clean", codeIsCleanCmd.Name())

	// Find "release check" subcommand
	releaseCheckCmd, _, err := cmd.Find([]string{"release", "check"})
	require.NoError(t, err)
	require.NotNil(t, releaseCheckCmd)
	require.Equal(t, "check", releaseCheckCmd.Name())

	// Find "release exists" and "release not-exists" subcommands
	releaseExistsCmd, _, err := cmd.Find([]string{"release", "exists"})
	require.NoError(t, err)
	require.NotNil(t, releaseExistsCmd)
	require.Equal(t, "exists", releaseExistsCmd.Name())

	releaseNotExistsCmd, _, err := cmd.Find([]string{"release", "not-exists"})
	require.NoError(t, err)
	require.NotNil(t, releaseNotExistsCmd)
	require.Equal(t, "not-exists", releaseNotExistsCmd.Name())

	// Find "release drop" subcommand
	releaseDropCmd, _, err := cmd.Find([]string{"release", "drop"})
	require.NoError(t, err)
	require.NotNil(t, releaseDropCmd)
	require.Equal(t, "drop", releaseDropCmd.Name())

	// Find "release push" subcommand
	releasePushCmd, _, err := cmd.Find([]string{"release", "push"})
	require.NoError(t, err)
	require.NotNil(t, releasePushCmd)
	require.Equal(t, "push", releasePushCmd.Name())

	// Find "release do" subcommand
	releaseDoCmd, _, err := cmd.Find([]string{"release", "do"})
	require.NoError(t, err)
	require.NotNil(t, releaseDoCmd)
	require.Equal(t, "do", releaseDoCmd.Name())

	// Find "comp" subcommand
	compSub, _, err := cmd.Find([]string{"comp", "commonz", "update"})
	require.NoError(t, err)
	require.NotNil(t, compSub)
	require.Equal(t, "update", compSub.Name())

	compTestSub, _, err := cmd.Find([]string{"comp", "commonz", "test"})
	require.NoError(t, err)
	require.NotNil(t, compTestSub)
	require.Equal(t, "test", compTestSub.Name())

	// Find "comp flowz benchmark update" and "run" subcommands
	benchUpdateSub, _, err := cmd.Find([]string{"comp", "flowz", "benchmark", "update"})
	require.NoError(t, err)
	require.NotNil(t, benchUpdateSub)
	require.Equal(t, "update", benchUpdateSub.Name())

	benchRunSub, _, err := cmd.Find([]string{"comp", "flowz", "benchmark", "run"})
	require.NoError(t, err)
	require.NotNil(t, benchRunSub)
	require.Equal(t, "run", benchRunSub.Name())
}
