package cmdcyclicimports_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles/cmdcheck/cmdcyclicimports"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdCyclicImports(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		return dir, dirA
	}

	t.Run("Passes when directory has no cycles", func(t *testing.T) {
		dir, _ := setupWorkspace(t)

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{dir})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when directory has a cycle", func(t *testing.T) {
		dir, dirA := setupWorkspace(t)
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{dir})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Fails with nested submodule cycle", func(t *testing.T) {
		dir := t.TempDir()

		dirModA := filepath.Join(dir, "mod1", "moda")
		require.NoError(t, os.MkdirAll(dirModA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "go.mod"), []byte("module example.com/mod1/moda\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "a.go"), []byte("package moda\n\nimport _ \"example.com/mod1/modb\"\n"), 0o644))

		dirModB := filepath.Join(dir, "mod1", "modb")
		require.NoError(t, os.MkdirAll(dirModB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "go.mod"), []byte("module example.com/mod1/modb\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "b.go"), []byte("package modb\n\nimport _ \"example.com/mod1/moda/submod\"\n"), 0o644))

		dirSubmod := filepath.Join(dirModA, "submod")
		require.NoError(t, os.MkdirAll(dirSubmod, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "go.mod"), []byte("module example.com/mod1/moda/submod\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "sub.go"), []byte("package submod\n\nfunc Sub() {}\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{dir})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to current directory when no argument is provided", func(t *testing.T) {
		dir, _ := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		cmd := cmdcyclicimports.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})
}
