package cmdgetversion_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdgetversion"
	"github.com/stretchr/testify/require"
)

const sampleGomod = `module testmod

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/versionz v0.0.90
	github.com/spf13/cobra v1.10.2
)
`

const sampleMultiVersionGomod = `module testmod

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/versionz v0.0.95
	github.com/spf13/cobra v1.10.2
)
`

func TestUnitCmdGetVersion(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name           string
		args           []string
		stdinContent   string
		setupFile      bool
		initialContent string
		expectedErr    string
		validate       func(t *testing.T, stdout string)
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

		cmd := cmdgetversion.NewCommand(ctx)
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
			s.validate(t, outBuf.String())
		}
	}

	t.Run("Extracts single unique version from file and writes to stdout", func(t *testing.T) {
		check(t, testScenario{
			name:      "Extracts single unique version from file and writes to stdout",
			setupFile: true,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				require.Equal(t, "v0.0.90\n", stdout)
			},
		})
	})

	t.Run("Extracts multiple unique versions from file and writes to stdout separated by newline", func(t *testing.T) {
		check(t, testScenario{
			name:           "Extracts multiple unique versions from file and writes to stdout separated by newline",
			setupFile:      true,
			initialContent: sampleMultiVersionGomod,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				require.Equal(t, "v0.0.90\nv0.0.95\n", stdout)
			},
		})
	})

	t.Run("Reads from stdin with dash argument and writes unique versions to stdout", func(t *testing.T) {
		check(t, testScenario{
			name:         "Reads from stdin with dash argument and writes unique versions to stdout",
			stdinContent: sampleMultiVersionGomod,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"-",
			},
			validate: func(t *testing.T, stdout string) {
				require.Equal(t, "v0.0.90\nv0.0.95\n", stdout)
			},
		})
	})

	t.Run("Produces empty stdout when no dependencies match prefix", func(t *testing.T) {
		check(t, testScenario{
			name:      "Produces empty stdout when no dependencies match prefix",
			setupFile: true,
			args: []string{
				"--prefix", "github.com/nonexistent/prefix",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				require.Empty(t, stdout)
			},
		})
	})

	t.Run("Returns error when file argument is missing", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when file argument is missing",
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
			},
			expectedErr: "accepts 1 arg(s), received 0",
		})
	})

	t.Run("Returns error when target file does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when target file does not exist",
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"non_existent_file.mod",
			},
			expectedErr: "failed to read file",
		})
	})

	t.Run("Returns error when file content has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:           "Returns error when file content has invalid syntax",
			setupFile:      true,
			initialContent: "invalid syntax {{{",
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"{{FILE}}",
			},
			expectedErr: "failed to get module versions",
		})
	})
}
