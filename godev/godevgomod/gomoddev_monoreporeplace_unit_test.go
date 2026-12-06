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
	"golang.org/x/mod/modfile"
)

func TestUnitMonoRepoReplace_Execute(t *testing.T) {
	ctx := context.Background()

	setupTestMonorepo := func(t *testing.T) (string, string, string) {
		t.Helper()
		dir := t.TempDir()

		// Root module
		rootMod := filepath.Join(dir, "go.mod")
		rootContent := "module github.com/example/monorepo\n\ngo 1.26.1\n"
		require.NoError(t, os.WriteFile(rootMod, []byte(rootContent), 0o644))

		// Module A
		dirA := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(dirA, 0o755))
		modA := filepath.Join(dirA, "go.mod")
		contentA := "module github.com/example/monorepo/pkgA\n\ngo 1.26.1\n"
		require.NoError(t, os.WriteFile(modA, []byte(contentA), 0o644))

		// Module B requires Module A and an external dependency
		dirB := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(dirB, 0o755))
		modB := filepath.Join(dirB, "go.mod")
		contentB := `module github.com/example/monorepo/pkgB

go 1.26.1

require (
	github.com/example/monorepo/pkgA v0.0.1
	github.com/spf13/cobra v1.10.2
)
`
		require.NoError(t, os.WriteFile(modB, []byte(contentB), 0o644))

		return dir, modA, modB
	}

	t.Run("Turns on replaces for required internal modules and leaves external modules untouched", func(t *testing.T) {
		dir, _, modB := setupTestMonorepo(t)

		op := godevop.MustExecute(ctx, &godevgomod.MonoRepoReplace{
			Dir: dir,
			On:  true,
		})

		require.Len(t, op.UpdatedFiles, 1)
		require.Equal(t, modB, op.UpdatedFiles[0])

		contentB, err := os.ReadFile(modB)
		require.NoError(t, err)

		f, err := modfile.Parse(modB, contentB, nil)
		require.NoError(t, err)

		require.Len(t, f.Replace, 1)
		require.Equal(t, "github.com/example/monorepo/pkgA", f.Replace[0].Old.Path)
		require.Equal(t, "../pkgA", f.Replace[0].New.Path)
		require.Empty(t, f.Replace[0].New.Version)

		// Idempotency: second run does not update files
		op2 := godevop.MustExecute(ctx, &godevgomod.MonoRepoReplace{
			Dir: dir,
			On:  true,
		})
		require.Empty(t, op2.UpdatedFiles)
	})

	t.Run("Turns off replaces for internal modules and preserves third-party replaces", func(t *testing.T) {
		dir, _, modB := setupTestMonorepo(t)

		contentWithReplaces := `module github.com/example/monorepo/pkgB

go 1.26.1

require (
	github.com/example/monorepo/pkgA v0.0.1
	github.com/spf13/cobra v1.10.2
)

replace github.com/example/monorepo/pkgA => ../pkgA
replace github.com/external/fork => github.com/external/fork v1.0.0
`
		require.NoError(t, os.WriteFile(modB, []byte(contentWithReplaces), 0o644))

		op := godevop.MustExecute(ctx, &godevgomod.MonoRepoReplace{
			Dir: dir,
			Off: true,
		})

		require.Len(t, op.UpdatedFiles, 1)
		require.Equal(t, modB, op.UpdatedFiles[0])

		contentB, err := os.ReadFile(modB)
		require.NoError(t, err)

		f, err := modfile.Parse(modB, contentB, nil)
		require.NoError(t, err)

		// Internal replace removed, third-party replace preserved!
		require.Len(t, f.Replace, 1)
		require.Equal(t, "github.com/external/fork", f.Replace[0].Old.Path)
		require.Equal(t, "v1.0.0", f.Replace[0].New.Version)
	})

	t.Run("Returns error when both on and off are set", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.MonoRepoReplace{
			Dir: "/some/dir",
			On:  true,
			Off: true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "must specify either on or off")
	})

	t.Run("Returns error when neither on nor off is set", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.MonoRepoReplace{
			Dir: "/some/dir",
			On:  false,
			Off: false,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "must specify either on or off")
	})

	t.Run("Returns error when dir is empty", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.MonoRepoReplace{
			Dir: "",
			On:  true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "dir is required")
	})

	t.Run("Returns error when dir does not exist", func(t *testing.T) {
		_, err := godevop.Execute(ctx, &godevgomod.MonoRepoReplace{
			Dir: filepath.Join(t.TempDir(), "nonexistent"),
			On:  true,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "failed to stat directory")
	})

	t.Run("JSON serialization and deserialization with snake_case fields", func(t *testing.T) {
		rawJSON := `{"dir":"/tmp/test","on":true}`
		var runner godevgomod.MonoRepoReplace
		require.NoError(t, json.Unmarshal([]byte(rawJSON), &runner))
		require.Equal(t, "/tmp/test", runner.Dir)
		require.True(t, runner.On)
		require.False(t, runner.Off)

		runner.UpdatedFiles = []string{"/tmp/test/go.mod"}
		marshaled, err := json.Marshal(&runner)
		require.NoError(t, err)

		var payload map[string]any
		require.NoError(t, json.Unmarshal(marshaled, &payload))
		require.Contains(t, payload, "dir")
		require.Contains(t, payload, "on")
		require.Contains(t, payload, "updated_files")
	})
}
