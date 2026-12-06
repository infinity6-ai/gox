package cmdcyclic_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck/cmdcyclic"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdCyclic(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string) {
		t.Helper()
		dir := t.TempDir()

		dirA := filepath.Join(dir, "modA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/modA\n\ngo 1.26\n"), 0o644))

		dirB := filepath.Join(dir, "modB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/modB\n\ngo 1.26\n\nrequire example.com/modA v0.0.1\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26\n\nuse (\n\t./modA\n\t./modB\n)\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath
	}

	t.Run("Passes when workspace modules have no cycles", func(t *testing.T) {
		_, goworkPath := setupWorkspace(t)

		cmd := cmdcyclic.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when workspace modules have a cycle", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "modA", "go.mod"), []byte("module example.com/modA\n\ngo 1.26\n\nrequire example.com/modB v0.0.1\n"), 0o644))

		cmd := cmdcyclic.NewCommand(ctx)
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

		cmd := cmdcyclic.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})
}
