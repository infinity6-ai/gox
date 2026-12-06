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
	"golang.org/x/mod/modfile"
)

func TestUnitGomodReplaces_Execute(t *testing.T) {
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
		contentB := `module example.com/modB

go 1.26.1

require (
	example.com/modA v0.0.1
	github.com/spf13/cobra v1.10.2
)
`
		require.NoError(t, os.WriteFile(modBPath, []byte(contentB), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := `go 1.26.1

use (
	./modA
	./modB
)
`
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath, modAPath, modBPath
	}

	t.Run("Turns on replaces for modules listed in go.work", func(t *testing.T) {
		_, goworkPath, _, modBPath := setupWorkspace(t)

		op := godevop.MustExecute(ctx, &godevgowork.GomodReplaces{
			Gowork: goworkPath,
			On:     true,
		})

		require.Len(t, op.UpdatedFiles, 1)
		require.Equal(t, modBPath, op.UpdatedFiles[0])

		content, err := os.ReadFile(modBPath)
		require.NoError(t, err)

		f, err := modfile.Parse(modBPath, content, nil)
		require.NoError(t, err)

		require.Len(t, f.Replace, 1)
		require.Equal(t, "example.com/modA", f.Replace[0].Old.Path)
		require.Equal(t, "../modA", f.Replace[0].New.Path)

		// Idempotency
		op2 := godevop.MustExecute(ctx, &godevgowork.GomodReplaces{
			Gowork: goworkPath,
			On:     true,
		})
		require.Empty(t, op2.UpdatedFiles)
	})

	t.Run("Turns off replaces for modules listed in go.work", func(t *testing.T) {
		_, goworkPath, _, modBPath := setupWorkspace(t)

		// Add replaces first
		godevop.MustExecute(ctx, &godevgowork.GomodReplaces{
			Gowork: goworkPath,
			On:     true,
		})

		op := godevop.MustExecute(ctx, &godevgowork.GomodReplaces{
			Gowork: goworkPath,
			Off:    true,
		})

		require.Len(t, op.UpdatedFiles, 1)
		require.Equal(t, modBPath, op.UpdatedFiles[0])

		content, err := os.ReadFile(modBPath)
		require.NoError(t, err)

		f, err := modfile.Parse(modBPath, content, nil)
		require.NoError(t, err)
		require.Empty(t, f.Replace)
	})

	t.Run("Defaults to go.work in current working directory when Gowork is empty", func(t *testing.T) {
		dir, _, _, modBPath := setupWorkspace(t)

		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		op := godevop.MustExecute(ctx, &godevgowork.GomodReplaces{
			Gowork: "",
			On:     true,
		})
		require.Len(t, op.UpdatedFiles, 1)
		require.Equal(t, modBPath, op.UpdatedFiles[0])
	})

	t.Run("Returns error when both on and off are set", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.GomodReplaces{
			Gowork: "go.work",
			On:     true,
			Off:    true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "must specify either on or off")
	})

	t.Run("Returns error when neither on nor off is set", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.GomodReplaces{
			Gowork: "go.work",
			On:     false,
			Off:    false,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "must specify either on or off")
	})

	t.Run("Returns error when go.work file does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.GomodReplaces{
			Gowork: "/nonexistent/go.work",
			On:     true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to read go.work file")
	})

	t.Run("Returns error when go.work content is invalid", func(t *testing.T) {
		dir := t.TempDir()
		invalidPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(invalidPath, []byte("invalid go.work syntax {{{"), 0o644))

		_, err := godevop.Execute(ctx, &godevgowork.GomodReplaces{
			Gowork: invalidPath,
			On:     true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to parse go.work file")
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		cancelCtx, cancel := context.WithCancel(ctx)
		cancel()

		_, err := godevop.Execute(cancelCtx, &godevgowork.GomodReplaces{
			Gowork: "go.work",
			On:     true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "context canceled")
	})

	t.Run("Returns error when GomodReplaces instance is nil", func(t *testing.T) {
		_, err := godevop.Execute(ctx, (*godevgowork.GomodReplaces)(nil))
		require.Error(t, err)
		require.Contains(t, err.Error(), "GomodReplaces instance cannot be nil")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"gowork":"go.work","on":true}`
		var runner godevgowork.GomodReplaces
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.work", runner.Gowork)
		require.True(t, runner.On)
		require.False(t, runner.Off)

		runner.UpdatedFiles = []string{"/tmp/go.mod"}
		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "gowork")
		require.Contains(t, payload, "on")
		require.Contains(t, payload, "updated_files")
	})
}
