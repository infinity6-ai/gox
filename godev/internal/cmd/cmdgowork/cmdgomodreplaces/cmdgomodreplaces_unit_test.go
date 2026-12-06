package cmdgomodreplaces_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdgomodreplaces"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGomodReplaces(t *testing.T) {
	ctx := context.Background()

	setupWorkspace := func(t *testing.T) (string, string, string) {
		t.Helper()
		dir := t.TempDir()

		pkgADir := filepath.Join(dir, "pkgA")
		require.NoError(t, os.MkdirAll(pkgADir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(pkgADir, "go.mod"), []byte("module example.com/pkgA\n\ngo 1.26.1\n"), 0o644))

		pkgBDir := filepath.Join(dir, "pkgB")
		require.NoError(t, os.MkdirAll(pkgBDir, 0o755))
		modB := filepath.Join(pkgBDir, "go.mod")
		contentB := "module example.com/pkgB\n\ngo 1.26.1\n\nrequire example.com/pkgA v0.0.1\n"
		require.NoError(t, os.WriteFile(modB, []byte(contentB), 0o644))

		goworkPath := filepath.Join(dir, "go.work")
		goworkContent := "go 1.26.1\n\nuse (\n\t./pkgA\n\t./pkgB\n)\n"
		require.NoError(t, os.WriteFile(goworkPath, []byte(goworkContent), 0o644))

		return dir, goworkPath, modB
	}

	type testScenario struct {
		name        string
		args        func(goworkPath string) []string
		expectedErr string
		validate    func(t *testing.T, stdout string, modB string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		_, goworkPath, modB := setupWorkspace(t)

		cmd := cmdgomodreplaces.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetErr(&outBuf)

		args := s.args(goworkPath)
		cmd.SetArgs(args)

		err := cmd.ExecuteContext(ctx)
		if s.expectedErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}

		require.NoError(t, err)
		if s.validate != nil {
			s.validate(t, outBuf.String(), modB)
		}
	}

	t.Run("Executes with --on flag and updates go.mod with replace directives", func(t *testing.T) {
		check(t, testScenario{
			name: "Executes with --on flag and updates go.mod with replace directives",
			args: func(goworkPath string) []string {
				return []string{"--on", goworkPath}
			},
			validate: func(t *testing.T, stdout string, modB string) {
				require.Contains(t, stdout, modB)
				content, err := os.ReadFile(modB)
				require.NoError(t, err)
				require.Contains(t, string(content), "replace example.com/pkgA => ../pkgA")
			},
		})
	})

	t.Run("Executes with --off flag and removes replace directives", func(t *testing.T) {
		check(t, testScenario{
			name: "Executes with --off flag and removes replace directives",
			args: func(goworkPath string) []string {
				// first add replace
				cmdAdd := cmdgomodreplaces.NewCommand(ctx)
				cmdAdd.SetArgs([]string{"--on", goworkPath})
				require.NoError(t, cmdAdd.ExecuteContext(ctx))

				return []string{"--off", goworkPath}
			},
			validate: func(t *testing.T, stdout string, modB string) {
				require.Contains(t, stdout, modB)
				content, err := os.ReadFile(modB)
				require.NoError(t, err)
				require.NotContains(t, string(content), "replace example.com/pkgA")
			},
		})
	})

	t.Run("Defaults to go.work when no file argument is given", func(t *testing.T) {
		dir, _, modB := setupWorkspace(t)
		cwd, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(dir))
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		cmd := cmdgomodreplaces.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetArgs([]string{"--on"})
		require.NoError(t, cmd.ExecuteContext(ctx))

		require.Contains(t, outBuf.String(), modB)
		content, err := os.ReadFile(modB)
		require.NoError(t, err)
		require.Contains(t, string(content), "replace example.com/pkgA => ../pkgA")
	})

	t.Run("Returns error when both --on and --off flags are provided", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when both --on and --off flags are provided",
			args: func(goworkPath string) []string {
				return []string{"--on", "--off", goworkPath}
			},
			expectedErr: "must specify either --on or --off",
		})
	})

	t.Run("Returns error when neither --on nor --off flag is provided", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when neither --on nor --off flag is provided",
			args: func(goworkPath string) []string {
				return []string{goworkPath}
			},
			expectedErr: "must specify either --on or --off",
		})
	})

	t.Run("Returns error when go.work file does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when go.work file does not exist",
			args: func(goworkPath string) []string {
				return []string{"--on", "/nonexistent/go.work"}
			},
			expectedErr: "failed to process go.work module replaces",
		})
	})
}
