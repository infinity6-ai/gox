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
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/testmod/pkgA\"\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modPath,
		})
		require.Empty(t, op.Cycles)
		require.Empty(t, op.OutputContent)
	})

	t.Run("Fails when module has direct cycle between packages", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nimport _ \"example.com/testmod/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/testmod/pkgA\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "pkgA -> pkgB -> pkgA")
		require.Contains(t, op.OutputContent, "pkgA imports pkgB in")
		require.Contains(t, op.OutputContent, "pkgB imports pkgA in")
	})

	t.Run("Fails when module has containment cycle with nested subdirectories", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		// Directory moda imports modb
		dirModA := filepath.Join(dir, "mod1", "moda")
		require.NoError(t, os.MkdirAll(dirModA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "a.go"), []byte("package moda\n\nimport _ \"example.com/testmod/mod1/modb\"\n"), 0o644))

		// Directory modb imports moda/submod
		dirModB := filepath.Join(dir, "mod1", "modb")
		require.NoError(t, os.MkdirAll(dirModB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModB, "b.go"), []byte("package modb\n\nimport _ \"example.com/testmod/mod1/moda/submod\"\n"), 0o644))

		// Nested directory moda/submod (inside moda tree)
		dirSubmod := filepath.Join(dirModA, "submod")
		require.NoError(t, os.MkdirAll(dirSubmod, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirSubmod, "sub.go"), []byte("package submod\n\nfunc Sub() {}\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "mod1/moda -> mod1/modb -> mod1/moda/submod (inside mod1/moda)")
		require.Contains(t, op.OutputContent, "mod1/moda imports mod1/modb in")
		require.Contains(t, op.OutputContent, "mod1/modb imports mod1/moda/submod in")
	})

	t.Run("Fails when module has transitive multi-hop cycle", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nimport _ \"example.com/testmod/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/testmod/pkgC\"\n"), 0o644))

		dirC := filepath.Join(dir, "pkgC")
		require.NoError(t, os.MkdirAll(dirC, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirC, "c.go"), []byte("package pkgC\n\nimport _ \"example.com/testmod/pkgA\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod: modPath,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "pkgA -> pkgB -> pkgC -> pkgA")
	})

	t.Run("Excludes test files by default and detects cycle when IncludeTests is true", func(t *testing.T) {
		dir := t.TempDir()
		modPath := filepath.Join(dir, "go.mod")
		require.NoError(t, os.WriteFile(modPath, []byte("module example.com/testmod\n\ngo 1.26\n"), 0o644))

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a_test.go"), []byte("package pkgA_test\n\nimport _ \"example.com/testmod/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/testmod/pkgA\"\n"), 0o644))

		// Without IncludeTests: passes because a_test.go is ignored
		op := godevop.MustExecute(ctx, &godevgomod.CheckCyclicImports{
			Gomod:        modPath,
			IncludeTests: false,
		})
		require.Empty(t, op.Cycles)

		// With IncludeTests: fails because a_test.go is included
		_, err := godevop.Execute(ctx, &godevgomod.CheckCyclicImports{
			Gomod:        modPath,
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
