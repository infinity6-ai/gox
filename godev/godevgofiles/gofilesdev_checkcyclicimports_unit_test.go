package godevgofiles_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgofiles"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

func TestUnitCheckCyclicImports_Execute(t *testing.T) {
	ctx := context.Background()

	t.Run("Passes when modules form a clean DAG with no cycles", func(t *testing.T) {
		dir := t.TempDir()

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: dir,
		})
		require.Empty(t, op.Cycles)
		require.Empty(t, op.OutputContent)
	})

	t.Run("Fails when flat sibling modules have direct cycle (A -> B -> A)", func(t *testing.T) {
		dir := t.TempDir()

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: dir,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "example.com/pkgA -> example.com/pkgB -> example.com/pkgA")
	})

	t.Run("Fails when module imports another module which imports its nested submodule (moda -> modb -> moda/submod)", func(t *testing.T) {
		dir := t.TempDir()

		// Parent module: mod1/moda
		dirModA := filepath.Join(dir, "mod1", "moda")
		require.NoError(t, os.MkdirAll(dirModA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirModA, "go.mod"), []byte("module example.com/mod1/moda\n\ngo 1.26\n"), 0o644))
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

		op, err := godevop.Execute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: dir,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.NotEmpty(t, op.Cycles)
		require.Contains(t, op.OutputContent, "example.com/mod1/moda -> example.com/mod1/modb -> example.com/mod1/moda/submod (inside example.com/mod1/moda)")
		require.Contains(t, op.OutputContent, "example.com/mod1/moda imports example.com/mod1/modb in")
		require.Contains(t, op.OutputContent, "example.com/mod1/modb imports example.com/mod1/moda/submod in")
	})

	t.Run("Fails when deeply nested submodules have circular containment dependency", func(t *testing.T) {
		dir := t.TempDir()

		// Root module: x/y/z
		dirRoot := filepath.Join(dir, "x", "y", "z")
		require.NoError(t, os.MkdirAll(dirRoot, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirRoot, "go.mod"), []byte("module example.com/xyz\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirRoot, "root.go"), []byte("package xyz\n\nimport _ \"example.com/other\"\n"), 0o644))

		// External module: other
		dirOther := filepath.Join(dir, "other")
		require.NoError(t, os.MkdirAll(dirOther, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirOther, "go.mod"), []byte("module example.com/other\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirOther, "other.go"), []byte("package other\n\nimport _ \"example.com/xyz/deep/nested/sub\"\n"), 0o644))

		// Deeply nested submodule: x/y/z/deep/nested/sub
		dirDeep := filepath.Join(dirRoot, "deep", "nested", "sub")
		require.NoError(t, os.MkdirAll(dirDeep, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirDeep, "go.mod"), []byte("module example.com/xyz/deep/nested/sub\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirDeep, "deep.go"), []byte("package sub\n\nfunc Deep() {}\n"), 0o644))

		op, err := godevop.Execute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: dir,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
		require.Contains(t, op.OutputContent, "example.com/xyz -> example.com/other -> example.com/xyz/deep/nested/sub (inside example.com/xyz)")
	})

	t.Run("Passes when parent module imports its own submodules without external cycle", func(t *testing.T) {
		dir := t.TempDir()

		dirParent := filepath.Join(dir, "parent")
		require.NoError(t, os.MkdirAll(dirParent, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirParent, "go.mod"), []byte("module example.com/parent\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirParent, "p.go"), []byte("package parent\n\nimport _ \"example.com/parent/child\"\n"), 0o644))

		dirChild := filepath.Join(dirParent, "child")
		require.NoError(t, os.MkdirAll(dirChild, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirChild, "go.mod"), []byte("module example.com/parent/child\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirChild, "c.go"), []byte("package child\n\nfunc C() {}\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: dir,
		})
		require.Empty(t, op.Cycles)
	})

	t.Run("Excludes test files by default and detects cycle when IncludeTests is true", func(t *testing.T) {
		dir := t.TempDir()

		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a.go"), []byte("package pkgA\n\nfunc A() {}\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirA, "a_test.go"), []byte("package pkgA_test\n\nimport _ \"example.com/pkgB\"\n"), 0o644))

		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "go.mod"), []byte("module example.com/pkgB\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dirB, "b.go"), []byte("package pkgB\n\nimport _ \"example.com/pkgA\"\n"), 0o644))

		// Without IncludeTests: passes because a_test.go is ignored
		op := godevop.MustExecute(ctx, &godevgofiles.CheckCyclicImports{
			Dir:          dir,
			IncludeTests: false,
		})
		require.Empty(t, op.Cycles)

		// With IncludeTests: fails because a_test.go is included
		_, err := godevop.Execute(ctx, &godevgofiles.CheckCyclicImports{
			Dir:          dir,
			IncludeTests: true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "found 1 cyclic dependency path(s)")
	})

	t.Run("Defaults to current directory when Dir is empty", func(t *testing.T) {
		dir := t.TempDir()
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/single\n\ngo 1.26\n"), 0o644))
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0o644))

		op := godevop.MustExecute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: "",
		})
		require.Empty(t, op.Cycles)
	})

	t.Run("Returns error when Dir does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgofiles.CheckCyclicImports{
			Dir: "/nonexistent/path/for/check",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to stat directory")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"dir":".","include_tests":true,"cycles":[["a","b","a"]]}`
		var runner godevgofiles.CheckCyclicImports
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, ".", runner.Dir)
		require.True(t, runner.IncludeTests)
		require.Len(t, runner.Cycles, 1)

		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "dir")
		require.Contains(t, payload, "include_tests")
		require.Contains(t, payload, "cycles")
	})
}
