package cmdnoreplaces_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdcheck/cmdnoreplaces"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdNoReplaces(t *testing.T) {
	ctx := context.Background()

	t.Run("Passes when go.mod has no replaces", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module test\n\ngo 1.26\n"), 0o644))

		cmd := cmdnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{modPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when go.mod has replaces", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module test\n\ngo 1.26\n\nreplace foo => ../foo\n"), 0o644))

		cmd := cmdnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{modPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
	})

	t.Run("Passes when go.work references clean modules", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse ./subA\n"), 0o644))

		cmd := cmdnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})

	t.Run("Fails when go.work references module with replaces", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n\nreplace foo => ../foo\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse ./subA\n"), 0o644))

		cmd := cmdnoreplaces.NewCommand(ctx)
		cmd.SetArgs([]string{goworkPath})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
	})

	t.Run("Reads from stdin with dash argument and fails when replaces exist", func(t *testing.T) {
		cmd := cmdnoreplaces.NewCommand(ctx)
		cmd.SetIn(strings.NewReader("module test\n\ngo 1.26\n\nreplace bar => ../bar\n"))
		cmd.SetArgs([]string{"-"})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
	})

	t.Run("Defaults to current directory when no argument is passed", func(t *testing.T) {
		dir := t.TempDir()
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		require.NoError(t, os.WriteFile("go.mod", []byte("module clean\n\ngo 1.26\n"), 0o644))

		cmd := cmdnoreplaces.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)
	})
}
