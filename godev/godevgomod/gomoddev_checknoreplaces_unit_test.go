package godevgomod_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

func TestUnitCheckNoReplaces_Execute(t *testing.T) {
	ctx := context.Background()

	t.Run("Passes when single go.mod has no replaces", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module test\n\ngo 1.26.1\n\nrequire foo v1.0.0\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckNoReplaces{
			Target: modPath,
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Fails when single go.mod has replaces", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		content := "module test\n\ngo 1.26.1\n\nrequire foo v1.0.0\n\nreplace foo => ../foo\n"
		require.NoError(t, os.WriteFile(modPath, []byte(content), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckNoReplaces{
			Target: modPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
		require.Len(t, op.FoundReplaces, 1)
		require.Equal(t, "foo", op.FoundReplaces[0].OldPath)
		require.Equal(t, "../foo", op.FoundReplaces[0].NewPath)
	})

	t.Run("Passes when directory tree has no replaces", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n"), 0o644))

		subB := filepath.Join(dir, "subB")
		require.NoError(t, os.MkdirAll(subB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subB, "go.mod"), []byte("module b\n\ngo 1.26\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckNoReplaces{
			Target: dir,
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Fails when directory tree contains go.mod files with replaces", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n\nreplace foo => ../foo\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckNoReplaces{
			Target: dir,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
		require.Len(t, op.FoundReplaces, 1)
	})

	t.Run("Passes when go.work references modules with no replaces", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse ./subA\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckNoReplaces{
			Target: goworkPath,
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Fails when go.work references modules with replaces", func(t *testing.T) {
		dir := t.TempDir()
		subA := filepath.Join(dir, "subA")
		require.NoError(t, os.MkdirAll(subA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(subA, "go.mod"), []byte("module a\n\ngo 1.26\n\nreplace bar => ../bar\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse ./subA\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckNoReplaces{
			Target: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
		require.Len(t, op.FoundReplaces, 1)
		require.Equal(t, "bar", op.FoundReplaces[0].OldPath)
	})

	t.Run("Passes when stdin (-) has no replaces", func(t *testing.T) {
		op := godevop.MustExecute(ctx, &godevgomod.CheckNoReplaces{
			Target:       "-",
			InputContent: "module test\n\ngo 1.26\n\nrequire foo v1.0.0\n",
		})
		require.Empty(t, op.FoundReplaces)
	})

	t.Run("Fails when stdin (-) has replaces", func(t *testing.T) {
		op, err := godevop.Execute(ctx, &godevgomod.CheckNoReplaces{
			Target:       "-",
			InputContent: "module test\n\ngo 1.26\n\nrequire foo v1.0.0\n\nreplace foo => ../foo\n",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 replace directive(s)")
		require.Len(t, op.FoundReplaces, 1)
	})

	t.Run("Returns error when target does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.CheckNoReplaces{
			Target: "/nonexistent/path/go.mod",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to stat")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"target":"go.mod","found_replaces":[{"file":"go.mod","old_path":"foo","new_path":"bar"}]}`
		var runner godevgomod.CheckNoReplaces
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.mod", runner.Target)
		require.Len(t, runner.FoundReplaces, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "target")
		require.Contains(t, payload, "found_replaces")
	})
}
