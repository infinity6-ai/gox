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

		modAPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA/pkgA\"\n"), 0o644))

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
		require.NoError(t, os.WriteFile(filepath.Join(dir, "pkgA", "a.go"), []byte("package pkgA\n\nimport _ \"example.com/pkgA/pkgB\"\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{modAPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Fails with nested directory containment cycle", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		dirModA := filepath.Join(dir, "mod1", "moda")
		require.NoError(t, os.MkdirAll(dirModA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "a.go"), []byte("package moda\n\nimport _ \"example.com/testmod/mod1/modb\"\n"), 0o644))

		dirModB := filepath.Join(dir, "mod1", "modb")
		require.NoError(t, os.MkdirAll(dirModB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "b.go"), []byte("package modb\n\nimport _ \"example.com/testmod/mod1/moda/submod\"\n"), 0o644))

		dirSubmod := filepath.Join(dirModA, "submod")
		require.NoError(t, os.MkdirAll(dirSubmod, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "sub.go"), []byte("package submod\n\nfunc Sub() {}\n"), 0o644))

		cmd := cmdcyclicimports.NewCommand(ctx)
		cmd.SetArgs([]string{modPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Excludes test files by default and detects cycle when --include-tests is passed", func(t *testing.T) {
		dir, modAPath := setupWorkspace(t)
		testA := filepath.Join(dir, "pkgA", "a_test.go")
		require.NoError(t, os.WriteFile(testA, []byte("package pkgA_test\n\nimport (\n\t\"testing\"\n\t_ \"example.com/pkgA/pkgB\"\n)\nfunc TestA(t *testing.T) {}\n"), 0o644))

		// Without flag: passes
		cmd1 := cmdcyclicimports.NewCommand(ctx)
		cmd1.SetArgs([]string{modAPath})
		require.NoError(t, cmd1.ExecuteContext(ctx))

		// With flag: fails
		cmd2 := cmdcyclicimports.NewCommand(ctx)
		cmd2.SetArgs([]string{"--include-tests", modAPath})
		err := cmd2.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to go.mod in current working directory when no argument is provided", func(t *testing.T) {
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
