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

func TestUnitCheckCyclicImports_Execute(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string, string, string) {
		t.Helper()
		dir := t.TempDir()

		dirA := filepath.Join(dir, "modA")
		require.NoError(t, os.MkdirAll(filepath.Join(dirA, "pkg1"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dirA, "pkg2"), 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/modA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "pkg1", "p1.go"), []byte("package pkg1\n\nfunc P1() {}\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "pkg2", "p2.go"), []byte("package pkg2\n\nimport _ \"example.com/modA/pkg1\"\n"), 0o644))

		dirB := filepath.Join(dir, "modB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		modBPath := filepath.Join(dirB, "go.mod")
		require.NoError(t, os.WriteFile(modBPath, []byte("module example.com/modB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package modB\n\nfunc B() {}\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26\n\nuse (\n\t./modA\n\t./modB\n)\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath, modAPath, modBPath
	}

	t.Run("Passes when all modules referenced in go.work have no internal cyclic imports", func(t *testing.T) {
		_, goworkPath, _, _ := setupWorkspace(t)

		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclicImports{
			Gowork: goworkPath,
		})
		require.Empty(t, op.Cycles)
		require.Empty(t, op.OutputContent)
	})

	t.Run("Fails when any module in go.work has a package or directory cyclic import", func(t *testing.T) {
		dir, goworkPath, _, _ := setupWorkspace(t)

		// Create a cycle inside modA: pkg1 imports pkg2, while pkg2 imports pkg1
		fileP1 := filepath.Join(dir, "modA", "pkg1", "p1.go")
		require.NoError(t, os.WriteFile(fileP1, []byte("package pkg1\n\nimport _ \"example.com/modA/pkg2\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckCyclicImports{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Len(t, op.Cycles, 1)
		require.Contains(t, op.OutputContent, "pkg1 -> pkg2 -> pkg1")
	})

	t.Run("Defaults to go.work in current working directory when Gowork is empty", func(t *testing.T) {
		dir, _, _, _ := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclicImports{
			Gowork: "",
		})
		require.Empty(t, op.Cycles)
	})

	t.Run("Returns error when go.work file does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.CheckCyclicImports{
			Gowork: "/nonexistent/go.work",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to read go.work file")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"gowork":"go.work","include_tests":true,"cycles":[["pkg1","pkg2","pkg1"]]}`
		var runner godevgowork.CheckCyclicImports
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.work", runner.Gowork)
		require.True(t, runner.IncludeTests)
		require.Len(t, runner.Cycles, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "gowork")
		require.Contains(t, payload, "include_tests")
		require.Contains(t, payload, "cycles")
	})
}
