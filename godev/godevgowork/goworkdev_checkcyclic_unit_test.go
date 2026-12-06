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
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package modA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "modB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/modB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package modB\n\nimport _ \"example.com/modA\"\n"), 0o644))

		dirC := filepath.Join(dir, "modC")
		require.NoError(t, os.MkdirAll(dirC, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirC, "go.mod"), []byte("module example.com/modC\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirC, "c.go"), []byte("package modC\n\nimport _ \"example.com/modB\"\n"), 0o644))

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

	t.Run("Fails when workspace modules have direct mutual cycle with file attribution", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)

		// Make modA import modB in a.go (cycle: modA <-> modB)
		fileA := filepath.Join(dir, "modA", "a.go")
		require.NoError(t, os.WriteFile(fileA, []byte("package modA\n\nimport _ \"example.com/modB\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Len(t, op.Cycles, 1)
		require.Equal(t, []string{"example.com/modA", "example.com/modB", "example.com/modA"}, op.Cycles[0])
		require.Contains(t, op.OutputContent, "example.com/modA -> example.com/modB -> example.com/modA")
		require.Contains(t, op.OutputContent, "example.com/modA imports example.com/modB in")
	})

	t.Run("Fails when workspace modules have transitive cycle", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)

		// modC imports modB, modB imports modA, now modA imports modC (cycle: A -> C -> B -> A)
		fileA := filepath.Join(dir, "modA", "a.go")
		require.NoError(t, os.WriteFile(fileA, []byte("package modA\n\nimport _ \"example.com/modC\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Len(t, op.Cycles, 1)
		require.Equal(t, []string{"example.com/modA", "example.com/modC", "example.com/modB", "example.com/modA"}, op.Cycles[0])
	})

	t.Run("Excludes test files by default and detects cycle only when IncludeTests is true", func(t *testing.T) {
		dir, goworkPath := setupWorkspace(t)

		// modB imports modA in b.go. Put import of modB in a_test.go only!
		testA := filepath.Join(dir, "modA", "a_test.go")
		require.NoError(t, os.WriteFile(testA, []byte("package modA_test\n\nimport (\n\t\"testing\"\n\t_ \"example.com/modB\"\n)\nfunc TestA(t *testing.T) {}\n"), 0o644))

		// Without IncludeTests: passes because a_test.go is ignored
		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclic{
			Gowork:       goworkPath,
			IncludeTests: false,
		})
		require.Empty(t, op.Cycles)

		// With IncludeTests: fails because a_test.go is included
		_, err := godevop.Execute(ctx, &godevgowork.CheckCyclic{
			Gowork:       goworkPath,
			IncludeTests: true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Does not fail on go.mod require entries when no actual code imports exist", func(t *testing.T) {
		dir := t.TempDir()

		dirA := filepath.Join(dir, "modA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/modA\n\ngo 1.26\n\nrequire example.com/modB v0.0.1\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package modA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "modB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/modB\n\ngo 1.26\n\nrequire example.com/modA v0.0.1\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package modB\n\nfunc B() {}\n"), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		require.NoError(t, os.WriteFile(goworkPath, []byte("go 1.26\n\nuse (\n\t./modA\n\t./modB\n)\n"), 0o644))

		// go.mod has mutual require, but NO .go file imports the other. AST parsing correctly reports no cycles!
		op := godevop.MustExecute(ctx, &godevgowork.CheckCyclic{
			Gowork: goworkPath,
		})
		require.Empty(t, op.Cycles)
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
		rawJSON := `{"gowork":"go.work","include_tests":true,"cycles":[["example.com/a","example.com/b","example.com/a"]]}`
		var runner godevgowork.CheckCyclic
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
