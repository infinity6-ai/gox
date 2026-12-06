package godevgowork_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgowork"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

func TestUnitCheckGomodNoReplaces_Execute(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string, string, string) {
		t.Helper()
		dir := t.TempDir()

		dirA := filepath.Join(dir, "modA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/modA\n\ngo 1.26.1\n"), 0o644))

		dirB := filepath.Join(dir, "modB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		modBPath := filepath.Join(dirB, "go.mod")
		require.NoError(t, os.WriteFile(modBPath, []byte("module example.com/modB\n\ngo 1.26.1\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26.1\n\nuse (\n\t./modA\n\t./modB\n)\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath, modAPath, modBPath
	}

	t.Run("Passes when all referenced go.mod files have no replaces", func(t *testing.T) {
		_, goworkPath, _, _ := setupWorkspace(t)

		op := godevop.MustExecute(ctx, &godevgowork.CheckGomodNoReplaces{
			Gowork: goworkPath,
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Fails when any referenced go.mod has replaces", func(t *testing.T) {
		_, goworkPath, _, modBPath := setupWorkspace(t)
		require.NoError(t, os.WriteFile(modBPath, []byte("module example.com/modB\n\ngo 1.26.1\n\nreplace foo => ../foo\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckGomodNoReplaces{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
		require.Len(t, op.FoundReplaces, 1)
		require.Equal(t, "foo", op.FoundReplaces[0].OldPath)
		require.Equal(t, "../foo", op.FoundReplaces[0].NewPath)
	})

	t.Run("Defaults to go.work in current working directory when Gowork is empty", func(t *testing.T) {
		dir, _, _, _ := setupWorkspace(t)

		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		op := godevop.MustExecute(ctx, &godevgowork.CheckGomodNoReplaces{
			Gowork: "",
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Returns error when go.work file does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.CheckGomodNoReplaces{
			Gowork: "/nonexistent/go.work",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to read go.work file")
	})

	t.Run("Returns error when go.work file content is invalid", func(t *testing.T) {
		dir := t.TempDir()
		invalidPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(invalidPath, []byte("invalid go.work syntax {{{"), 0o644))

		_, err := godevop.Execute(ctx, &godevgowork.CheckGomodNoReplaces{
			Gowork: invalidPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to parse go.work file")
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()

		_, err := godevop.Execute(cancelCtx, &godevgowork.CheckGomodNoReplaces{
			Gowork: "go.work",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "context canceled")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"gowork":"go.work","found_replaces":[{"file":"modB/go.mod","old_path":"foo","new_path":"bar"}]}`
		var runner godevgowork.CheckGomodNoReplaces
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.work", runner.Gowork)
		require.Len(t, runner.FoundReplaces, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "gowork")
		require.Contains(t, payload, "found_replaces")
	})
}
