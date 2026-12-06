package cmdsetversion_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdsetversion"
	"github.com/stretchr/testify/require"
)

const sampleGomod = `module testmod

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.1
	github.com/spf13/cobra v1.10.2
)
`

func TestUnitCmdSetVersion(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name           string
		args           []string
		stdinContent   string
		setupFile      bool
		initialContent string
		expectedErr    string
		validate       func(t *testing.T, stdout string, filePath string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		tmpDir := t.TempDir()
		var targetFilePath string
		if s.setupFile {
			targetFilePath = filepath.Join(tmpDir, "go.mod")
			content := s.initialContent
			if content == "" {
				content = sampleGomod
			}
			err := os.WriteFile(targetFilePath, []byte(content), 0o644)
			require.NoError(t, err)
		}

		cmd := cmdsetversion.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetErr(&outBuf)

		if s.stdinContent != "" {
			cmd.SetIn(strings.NewReader(s.stdinContent))
		}

		var finalArgs []string
		for _, a := range s.args {
			if a == "{{FILE}}" {
				finalArgs = append(finalArgs, targetFilePath)
			} else {
				finalArgs = append(finalArgs, a)
			}
		}
		cmd.SetArgs(finalArgs)

		err := cmd.ExecuteContext(ctx)
		if s.expectedErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}

		require.NoError(t, err)
		if s.validate != nil {
			s.validate(t, outBuf.String(), targetFilePath)
		}
	}

	t.Run("Writes to stdout when not inplace and leaves file untouched", func(t *testing.T) {
		check(t, testScenario{
			name:      "Writes to stdout when not inplace and leaves file untouched",
			setupFile: true,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.99",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string, filePath string) {
				require.Contains(t, stdout, "github.com/infinity6-ai/gox/commonz v0.0.99")
				fileBytes, err := os.ReadFile(filePath)
				require.NoError(t, err)
				require.Equal(t, sampleGomod, string(fileBytes))
			},
		})
	})

	t.Run("Modifies file in-place and produces empty stdout when inplace", func(t *testing.T) {
		check(t, testScenario{
			name:      "Modifies file in-place and produces empty stdout when inplace",
			setupFile: true,
			args: []string{
				"--inplace",
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.99",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string, filePath string) {
				require.Empty(t, stdout)
				fileBytes, err := os.ReadFile(filePath)
				require.NoError(t, err)
				require.Contains(t, string(fileBytes), "github.com/infinity6-ai/gox/commonz v0.0.99")
			},
		})
	})

	t.Run("Reads from stdin with dash argument and writes to stdout", func(t *testing.T) {
		check(t, testScenario{
			name:         "Reads from stdin with dash argument and writes to stdout",
			stdinContent: sampleGomod,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.55",
				"-",
			},
			validate: func(t *testing.T, stdout string, filePath string) {
				require.Contains(t, stdout, "github.com/infinity6-ai/gox/commonz v0.0.55")
			},
		})
	})

	t.Run("Returns error when inplace is used with stdin", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when inplace is used with stdin",
			stdinContent: sampleGomod,
			args: []string{
				"--inplace",
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.55",
				"-",
			},
			expectedErr: "cannot use --inplace when reading from stdin",
		})
	})

	t.Run("Defaults to go.mod when no file argument is provided", func(t *testing.T) {
		tmpDir := t.TempDir()
		cwd, err := os.Getwd()
		require.NoError(t, err)
		err = os.Chdir(tmpDir)
		require.NoError(t, err)
		t.Cleanup(func() {
			_ = os.Chdir(cwd)
		})

		err = os.WriteFile("go.mod", []byte(sampleGomod), 0o644)
		require.NoError(t, err)

		cmd := cmdsetversion.NewCommand(ctx)
		var outBuf bytes.Buffer
		cmd.SetOut(&outBuf)
		cmd.SetArgs([]string{
			"--inplace",
			"--prefix", "github.com/infinity6-ai/gox",
			"--target-version", "v0.0.77",
		})

		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)
		require.Empty(t, outBuf.String())

		updated, err := os.ReadFile("go.mod")
		require.NoError(t, err)
		require.Contains(t, string(updated), "github.com/infinity6-ai/gox/commonz v0.0.77")
	})

	t.Run("Returns error when target file does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when target file does not exist",
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.55",
				"non_existent_file.mod",
			},
			expectedErr: "failed to stat file",
		})
	})

	t.Run("Returns error when go.mod content is invalid", func(t *testing.T) {
		check(t, testScenario{
			name:           "Returns error when go.mod content is invalid",
			setupFile:      true,
			initialContent: "invalid go mod syntax {{{",
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"--target-version", "v0.0.55",
				"{{FILE}}",
			},
			expectedErr: "failed to update module versions",
		})
	})
}
