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

func TestUnitCheckCyclicImports_Execute(t *testing.T) {
	ctx := context.Background()

	t.Run("Passes when module has no cycles", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modAPath,
		})
		require.Empty(t, op.Cycles)
		require.Empty(t, op.OutputContent)
	})

	t.Run("Fails when module has direct cycle with sibling module", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modAPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "example.com/pkgA -> example.com/pkgB -> example.com/pkgA")
	})

	t.Run("Fails when module imports another module which imports its nested submodule", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26\n"), 0o644))

		// Parent module: mod1/moda
		dirModA := filepath.Join(dir, "mod1", "moda")
		require.NoError(t, os.MkdirAll(dirModA, 0o755))
		modAPath := filepath.Join(dirModA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/mod1/moda\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "a.go"), []byte("package moda\n\nimport _ \"example.com/mod1/modb\"\n"), 0o644))

		// External module: mod1/modb
		dirModB := filepath.Join(dir, "mod1", "modb")
		require.NoError(t, os.MkdirAll(dirModB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "go.mod"), []byte("module example.com/mod1/modb\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "b.go"), []byte("package modb\n\nimport _ \"example.com/mod1/moda/submod\"\n"), 0o644))

		// Nested submodule: mod1/moda/submod (inside moda directory!)
		dirSubmod := filepath.Join(dirModA, "submod")
		require.NoError(t, os.MkdirAll(dirSubmod, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "go.mod"), []byte("module example.com/mod1/moda/submod\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "sub.go"), []byte("package submod\n\nfunc Sub() {}\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modAPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "example.com/mod1/moda -> example.com/mod1/modb -> example.com/mod1/moda/submod (inside example.com/mod1/moda)")
		require.Contains(t, op.OutputContent, "example.com/mod1/moda imports example.com/mod1/modb in")
		require.Contains(t, op.OutputContent, "example.com/mod1/modb imports example.com/mod1/moda/submod in")
	})

	t.Run("Excludes test files by default and detects cycle when IncludeTests is true", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.work"), []byte("go 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modAPath := filepath.Join(dirA, "go.mod")
		require.NoError(t, os.WriteFile(modAPath, []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a_test.go"), []byte("package pkgA_test\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		// Without IncludeTests: passes because a_test.go is ignored
		op := godevop.MustExecute(ctx, &godevgomod.CheckCyclicImports{
			Gomod:        modAPath,
			IncludeTests: false,
		})
		require.Empty(t, op.Cycles)

		// With IncludeTests: fails because a_test.go is included
		_, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod:        modAPath,
			IncludeTests: true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to go.mod in current working directory when Gomod is empty", func(t *testing.T) {
		dir := t.TempDir()
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/single\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: "",
		})
		require.Empty(t, op.Cycles)
	})

	t.Run("Returns error when go.mod file does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: "/nonexistent/path/go.mod",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to stat")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"gomod":"go.mod","include_tests":true,"cycles":[["a","b","a"]]}`
		var runner godevgomod.CheckCyclicImports
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "go.mod", runner.Gomod)
		require.True(t, runner.IncludeTests)
		require.Len(t, runner.Cycles, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "gomod")
		require.Contains(t, payload, "include_tests")
		require.Contains(t, payload, "cycles")
	})
}
