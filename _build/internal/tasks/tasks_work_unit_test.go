package tasks_test

import . "github.com/infinity6-ai/gox/_build/internal/tasks"

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/stretchr/testify/require"
)

func TestUnitTasksWorkInit(t *testing.T) {
	type testScenario struct {
		name         string
		existingWork string
		components   []string
		wantInWork   []string
		wantReplaces []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		tmpDir := t.TempDir()

		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/root\n\ngo 1.22\n"), 0o644))
		for _, mod := range []string{"mod1", "mod2"} {
			dir := filepath.Join(tmpDir, mod)
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/"+mod+"\n\ngo 1.22\n"), 0o644))
		}

		workPath := filepath.Join(tmpDir, "go.work")
		if s.existingWork != "" {
			require.NoError(t, os.WriteFile(workPath, []byte(s.existingWork), 0o644))
		}

		r := execllel.New(ctx, execllel.Options{
			SuppressLifecycleLog: true,
		})
		defer func() {
			_ = r.Close()
		}()

		require.NotPanics(t, func() {
			WorkInit(r, tmpDir, s.components...)
		})

		content, err := os.ReadFile(workPath)
		require.NoError(t, err)

		workStr := string(content)
		for _, want := range s.wantInWork {
			require.Contains(t, workStr, want, "expected %s in go.work", want)
		}
		for _, wantRepl := range s.wantReplaces {
			require.Contains(t, workStr, wantRepl, "expected %s in go.work", wantRepl)
		}
	}

	t.Run("Initializes go.work with provided components", func(t *testing.T) {
		check(t, testScenario{
			name:       "Initializes fresh go.work",
			components: []string{"mod1", "mod2"},
			wantInWork: []string{".", "./mod1", "./mod2"},
		})
	})

	t.Run("Preserves replace directives when updating existing go.work", func(t *testing.T) {
		check(t, testScenario{
			name: "Preserves replaces",
			existingWork: `go 1.26.1

use .

replace example.com/local => ../local
`,
			components:   []string{"mod1", "mod2"},
			wantInWork:   []string{".", "./mod1", "./mod2"},
			wantReplaces: []string{"replace example.com/local => ../local"},
		})
	})
}

func TestUnitTasksWorkInitExternalValidation(t *testing.T) {
	type testScenario struct {
		externalUseDirs []string
		components      []string
		wantPanic       bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		parentDir := t.TempDir()
		projectDir := filepath.Join(parentDir, "myproject")
		require.NoError(t, os.MkdirAll(projectDir, 0o755))

		require.NoError(t, os.WriteFile(filepath.Join(projectDir, "go.mod"), []byte("module example.com/myproject\n\ngo 1.22\n"), 0o644))
		for _, comp := range []string{"comp1", "comp2"} {
			dir := filepath.Join(projectDir, comp)
			require.NoError(t, os.MkdirAll(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/myproject/"+comp+"\n\ngo 1.22\n"), 0o644))
		}

		var useLines []string
		for _, u := range s.externalUseDirs {
			switch u {
			case ".":
				useLines = append(useLines, "\t./myproject")
			case "comp1":
				useLines = append(useLines, "\t./myproject/comp1")
			case "comp2":
				useLines = append(useLines, "\t./myproject/comp2")
			}
		}
		externalWorkContent := fmt.Sprintf("go 1.26.1\n\nuse (\n%s\n)\n", strings.Join(useLines, "\n"))
		externalWorkFile := filepath.Join(parentDir, "go.work")
		require.NoError(t, os.WriteFile(externalWorkFile, []byte(externalWorkContent), 0o644))

		t.Setenv("GOWORK", externalWorkFile)

		r := execllel.New(ctx, execllel.Options{
			SuppressLifecycleLog: true,
		})
		defer func() {
			_ = r.Close()
		}()

		if s.wantPanic {
			require.Panics(t, func() {
				WorkInit(r, projectDir, s.components...)
			})
		} else {
			require.NotPanics(t, func() {
				WorkInit(r, projectDir, s.components...)
			})
		}
	}

	t.Run("Panics when active external go.work is missing required components", func(t *testing.T) {
		check(t, testScenario{
			externalUseDirs: []string{".", "comp1"}, // missing comp2
			components:      []string{"comp1", "comp2"},
			wantPanic:       true,
		})
	})

	t.Run("Succeeds when active external go.work includes root and all components", func(t *testing.T) {
		check(t, testScenario{
			externalUseDirs: []string{".", "comp1", "comp2"},
			components:      []string{"comp1", "comp2"},
			wantPanic:       false,
		})
	})
}
