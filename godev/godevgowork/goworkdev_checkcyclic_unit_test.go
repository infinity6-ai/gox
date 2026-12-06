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

func TestUnitCheckCyclic_Execute(t *testing.T) {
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

		dirC := filepath.Join(dir, "modC")
		require.NoError(t, os.MkdirAll(dirC, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirC, "go.mod"), []byte("module example.com/modC\n\ngo 1.26\n\nrequire example.com/modB v0.0.1\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26\n\nuse (\n\t./modA\n\t./modB\n\t./modC\n)\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath
	}

	t.Run("Passes when workspace modules form a DAG with no cycles", func(t *testing.T) {
		_, goworkPath := setupWorkspace(t)

		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Empty(t, op.Cycles)
		require.Empty(t, op.OutputContent)
	})

	t.Run("Fails when workspace modules have direct mutual cycle", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)

		// Make modA require modB (cycle: modA <-> modB)
		modAPath := filepath.Join(dir, "modA", "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/modA\n\ngo 1.26\n\nrequire example.com/modB v0.0.1\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Len(t, op.Cycles, 1)
		require.Equal(t, []string{"example.com/modA", "example.com/modB", "example.com/modA"}, op.Cycles[0])
		require.Equal(t, "example.com/modA -> example.com/modB -> example.com/modA", op.OutputContent)
	})

	t.Run("Fails when workspace modules have transitive cycle", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)

		// modC requires modB, modB requires modA, now modA requires modC (cycle: A -> C -> B -> A)
		modAPath := filepath.Join(dir, "modA", "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/modA\n\ngo 1.26\n\nrequire example.com/modC v0.0.1\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Len(t, op.Cycles, 1)
		require.Equal(t, "example.com/modA -> example.com/modC -> example.com/modB -> example.com/modA", op.OutputContent)
	})

	t.Run("Defaults to go.work in current working directory when Gowork is empty", func(t *testing.T) {
		dir, _ := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclic{
			Gowork: "",
		})
		require.Empty(t, op.Cycles)
	})

	t.Run("Returns error when go.work file does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork: "/nonexistent/go.work",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to read go.work file")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"gowork":"go.work","cycles":[["example.com/a","example.com/b","example.com/a"]]}`
		var runner godevgowork.CheckCyclic
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.work", runner.Gowork)
		require.Len(t, runner.Cycles, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "gowork")
		require.Contains(t, payload, "cycles")
	})
}
