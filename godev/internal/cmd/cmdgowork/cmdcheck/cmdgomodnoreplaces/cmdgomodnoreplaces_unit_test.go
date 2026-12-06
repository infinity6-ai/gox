package cmdgomodnoreplaces_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdgomodnoreplaces"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGomodNoReplaces(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string, string) {
		t.Helper()
		dir := t.TempDir()

		pkgADir := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(pkgADir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(pkgADir, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))

		pkgBDir := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(pkgBDir, 0o755))
		modB := filepath.Join(pkgBDir, "go.mod")
		require.NoError(t, os.WriteFile(modB, []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse (\n\t./pkgA\n\t./pkgB\n)\n"), 0o644))

		return dir, goworkPath, modB
	}

	t.Run("Passes when go.work references clean modules", func(t *testing.T) {
		_, goworkPath, _ := setupWorkspace(t)

		cmd := cmdgomodnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when go.work references module with replaces", func(t *testing.T) {
		_, goworkPath, modB := setupWorkspace(t)
		require.NoError(t, os.WriteFile(modB, []byte("module example.com/pkgB\n\ngo 1.26\n\nreplace foo => ../foo\n"), 0o644))

		cmd := cmdgomodnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
	})

	t.Run("Defaults to go.work in current working directory when no argument is provided", func(t *testing.T) {
		dir, _, _ := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		cmd := cmdgomodnoreplaces.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})
}
