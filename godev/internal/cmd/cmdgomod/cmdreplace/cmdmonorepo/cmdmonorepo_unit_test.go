package cmdmonorepo_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdreplace/cmdmonorepo"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdMonoRepo(t *testing.T) {
	ctx := context.Background()

	setupMonorepo := func(t *testing.T) (string, string) {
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

		return dir, modB
	}

	type testScenario struct {
		name        string
		args        func(dir string) []string
		expectedErr string
		validate    func(t *testing.T, stdout string, dir string, modB string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		dir, modB := setupMonorepo(t)

		cmd := cmdmonorepo.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetErr(&outBuf)

		args := s.args(dir)
		cmd.SetArgs(args)

		err := cmd.ExecuteContext(ctx)
		if s.expectedErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}

		require.NoError(t, err)
		if s.validate != nil {
			s.validate(t, outBuf.String(), dir, modB)
		}
	}

	t.Run("Executes with --on flag and updates go.mod with replace directives", func(t *testing.T) {
		check(t, testScenario{
			name: "Executes with --on flag and updates go.mod with replace directives",
			args: func(dir string) []string {
				return []string{"--on", dir}
			},
			validate: func(t *testing.T, stdout string, dir string, modB string) {
				require.Contains(t, stdout, modB)
				content, err := os.ReadFile(modB)
				require.NoError(t, err)
				require.Contains(t, string(content), "replace example.com/pkgA => ../pkgA")
			},
		})
	})

	t.Run("Executes with --off flag and removes internal replace directives", func(t *testing.T) {
		check(t, testScenario{
			name: "Executes with --off flag and removes internal replace directives",
			args: func(dir string) []string {
				// first add replace
				cmdAdd := cmdmonorepo.NewCommand(ctx)
				cmdAdd.SetArgs([]string{"--on", dir})
				require.NoError(t, cmdAdd.ExecuteContext(ctx))

				return []string{"--off", dir}
			},
			validate: func(t *testing.T, stdout string, dir string, modB string) {
				require.Contains(t, stdout, modB)
				content, err := os.ReadFile(modB)
				require.NoError(t, err)
				require.NotContains(t, string(content), "replace example.com/pkgA")
			},
		})
	})

	t.Run("Returns error when both --on and --off flags are provided", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when both --on and --off flags are provided",
			args: func(dir string) []string {
				return []string{"--on", "--off", dir}
			},
			expectedErr: "must specify either --on or --off",
		})
	})

	t.Run("Returns error when neither --on nor --off flag is provided", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when neither --on nor --off flag is provided",
			args: func(dir string) []string {
				return []string{dir}
			},
			expectedErr: "must specify either --on or --off",
		})
	})

	t.Run("Returns error when dir argument is missing", func(t *testing.T) {
		cmd := cmdmonorepo.NewCommand(ctx)
		cmd.SetArgs([]string{"--on"})
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "accepts 1 arg(s), received 0")
	})

	t.Run("Returns error when dir does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when dir does not exist",
			args: func(dir string) []string {
				return []string{"--on", filepath.Join(dir, "nonexistent")}
			},
			expectedErr: "failed to process monorepo replaces",
		})
	})
}
