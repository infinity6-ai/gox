package cmdcyclicimports_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdcheck/cmdcyclicimports"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdCyclicImports(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		return dir, modAPath
	}

	t.Run("Passes when module has no cycles", func(t *testing.T) {
		_, modAPath := setupWorkspace(t)

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{modAPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when module has a cycle", func(t *testing.T) {
		dir, modAPath := setupWorkspace(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "pkgA", "a.go"), []byte("package pkgA\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{modAPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to go.mod in current working directory when no argument is provided", func(t *testing.T) {
		dir, _ := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(filepath.Join(dir, "pkgA")))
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
