package cmdcyclicimports_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdcyclicimports"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdCyclicImports(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()

		dirA := filepath.Join(dir, "modA")
		require.NoError(t, os.MkdirAll(filepath.Join(dirA, "pkg1"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dirA, "pkg2"), 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/modA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "pkg1", "p1.go"), []byte("package pkg1\n\nfunc P1() {}\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "pkg2", "p2.go"), []byte("package pkg2\n\nimport _ \"example.com/modA/pkg1\"\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26\n\nuse ./modA\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath
	}

	t.Run("Passes when modules in go.work have no internal cyclic imports", func(t *testing.T) {
		_, goworkPath := setupWorkspace(t)

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when any module in go.work has a cyclic import", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)
		fileP1 := filepath.Join(dir, "modA", "pkg1", "p1.go")
		require.NoError(t, os.WriteFile(fileP1, []byte("package pkg1\n\nimport _ \"example.com/modA/pkg2\"\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to go.work in current working directory when no argument is provided", func(t *testing.T) {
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
