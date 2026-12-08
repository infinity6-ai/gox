package tasks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/stretchr/testify/require"
)

// repoRoot resolves the repository root relative to this test file.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	return root
}

func TestUnitTasksFastRuns(t *testing.T) {
	ctx := context.Background()
	root := repoRoot(t)

	type testScenario struct {
		name string
		run  func(r *execllel.Runner)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		r := execllel.New(ctx, execllel.Options{
			Dir:                  root,
			SuppressLifecycleLog: true,
		})
		defer func() {
			_ = r.Close()
		}()

		require.NotPanics(t, func() {
			s.run(r)
		})
	}

	t.Run("Fmt succeeds on versionz", func(t *testing.T) {
		check(t, testScenario{
			name: "Fmt succeeds on versionz",
			run: func(r *execllel.Runner) {
				Fmt(r, "versionz")
			},
		})
	})

	t.Run("Lint succeeds on versionz", func(t *testing.T) {
		check(t, testScenario{
			name: "Lint succeeds on versionz",
			run: func(r *execllel.Runner) {
				Lint(r, "versionz")
			},
		})
	})

	t.Run("CheckUnit succeeds on versionz", func(t *testing.T) {
		check(t, testScenario{
			name: "CheckUnit succeeds on versionz",
			run: func(r *execllel.Runner) {
				CheckUnit(r, "versionz")
			},
		})
	})
}

func TestUnitTasksWorkInit(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	// Setup root module and 2 mock modules
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/root\n\ngo 1.22\n"), 0644))
	for _, mod := range []string{"modA", "modB"} {
		dir := filepath.Join(tmpDir, mod)
		require.NoError(t, os.MkdirAll(dir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/"+mod+"\n\ngo 1.22\n"), 0644))
	}

	r := execllel.New(ctx, execllel.Options{
		SuppressLifecycleLog: true,
	})
	defer func() {
		_ = r.Close()
	}()

	require.NotPanics(t, func() {
		WorkInit(r, tmpDir, "modA", "modB")
	})

	workFile := filepath.Join(tmpDir, "go.work")
	content, err := os.ReadFile(workFile)
	require.NoError(t, err)

	workContent := string(content)
	require.True(t, strings.Contains(workContent, "./modA"))
	require.True(t, strings.Contains(workContent, "./modB"))
}

func TestUnitTasksFailurePanics(t *testing.T) {
	ctx := context.Background()
	r := execllel.New(ctx, execllel.Options{
		SuppressLifecycleLog: true,
	})
	defer func() {
		_ = r.Close()
	}()

	// Running test on a nonexistent directory must fail and panic via MustWait
	require.Panics(t, func() {
		CheckUnit(r, "nonexistent-dir-xyz")
	})
}
