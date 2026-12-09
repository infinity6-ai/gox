package tasks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/shs"
	"github.com/infinity6-ai/gox/_build/internal/comps"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if shs.Init() {
		return
	}
	os.Exit(m.Run())
}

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

func TestUnitTasksGitOperations(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	// Initialize a temporary git repository
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = tmpDir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	runGit("init")
	runGit("config", "user.name", "Test User")
	runGit("config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "README.md"), []byte("# Test\n"), 0644))
	runGit("add", "README.md")
	runGit("commit", "-m", "initial commit")
	runGit("tag", "v1.0.0")

	type testScenario struct {
		name        string
		fn          func(r *execllel.Runner)
		expectPanic bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		r := execllel.New(ctx, execllel.Options{
			SuppressLifecycleLog: true,
		})
		defer func() {
			_ = r.Close()
		}()

		if s.expectPanic {
			require.Panics(t, func() {
				s.fn(r)
			})
		} else {
			require.NotPanics(t, func() {
				s.fn(r)
			})
		}
	}

	t.Run("CodeIsClean succeeds on clean repo", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				CodeIsClean(r, tmpDir)
			},
			expectPanic: false,
		})
	})

	t.Run("ReleaseExists succeeds for existing tag", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleaseExists(r, tmpDir, "v1.0.0", false)
			},
			expectPanic: false,
		})
	})

	t.Run("ReleaseExists succeeds with notFlag for non-existent tag", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleaseExists(r, tmpDir, "v2.0.0", true)
			},
			expectPanic: false,
		})
	})

	t.Run("ReleaseExists panics with notFlag for existing tag", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleaseExists(r, tmpDir, "v1.0.0", true)
			},
			expectPanic: true,
		})
	})

	t.Run("ReleaseExists panics for non-existent tag", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleaseExists(r, tmpDir, "v2.0.0", false)
			},
			expectPanic: true,
		})
	})

	t.Run("ReleasePush panics on empty version", func(t *testing.T) {
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleasePush(r, tmpDir, "")
			},
			expectPanic: true,
		})
	})

	t.Run("ReleasePush pushes HEAD and tags to origin", func(t *testing.T) {
		remoteDir := t.TempDir()
		bareCmd := exec.Command("git", "init", "--bare")
		bareCmd.Dir = remoteDir
		out, err := bareCmd.CombinedOutput()
		require.NoError(t, err, string(out))

		runGit("remote", "add", "origin", remoteDir)
		for _, comp := range comps.Names() {
			runGit("tag", comp+"/v1.0.0")
		}

		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				ReleasePush(r, tmpDir, "v1.0.0")
			},
			expectPanic: false,
		})

		// Verify remote received HEAD commit and tags
		verifyCmd := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/v1.0.0")
		verifyCmd.Dir = remoteDir
		require.NoError(t, verifyCmd.Run())

		verifyCompCmd := exec.Command("git", "rev-parse", "-q", "--verify", "refs/tags/versionz/v1.0.0")
		verifyCompCmd.Dir = remoteDir
		require.NoError(t, verifyCompCmd.Run())
	})

	t.Run("CodeIsClean panics on dirty repo", func(t *testing.T) {
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "dirty.txt"), []byte("dirty"), 0644))
		check(t, testScenario{
			fn: func(r *execllel.Runner) {
				CodeIsClean(r, tmpDir)
			},
			expectPanic: true,
		})
	})
}
