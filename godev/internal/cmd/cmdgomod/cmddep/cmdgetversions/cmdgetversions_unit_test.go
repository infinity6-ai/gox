package cmdgetversions_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmddep/cmdgetversions"
	"github.com/stretchr/testify/require"
)

const sampleGomod = `module testmod

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/submod v0.0.91 // indirect
	github.com/spf13/cobra v1.10.2
)
`

func TestUnitCmdGetVersions(t *testing.T) {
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

		cmd := cmdgetversions.NewCommand(ctx)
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

	t.Run("Extracts all dependencies in TSV format without flags", func(t *testing.T) {
		check(t, testScenario{
			name:      "Extracts all dependencies in TSV format without flags",
			setupFile: true,
			args: []string{
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				expected := "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue\n" +
					"github.com/infinity6-ai/gox/submod\tv0.0.91\tfalse\n" +
					"github.com/spf13/cobra\tv1.10.2\ttrue\n"
				require.Equal(t, expected, stdout)
			},
		})
	})

	t.Run("Filters by prefix", func(t *testing.T) {
		check(t, testScenario{
			name:      "Filters by prefix",
			setupFile: true,
			args: []string{
				"--prefix", "github.com/infinity6-ai/gox",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				expected := "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue\n" +
					"github.com/infinity6-ai/gox/submod\tv0.0.91\tfalse\n"
				require.Equal(t, expected, stdout)
			},
		})
	})

	t.Run("Filters only direct dependencies", func(t *testing.T) {
		check(t, testScenario{
			name:      "Filters only direct dependencies",
			setupFile: true,
			args: []string{
				"--direct",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				expected := "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue\n" +
					"github.com/spf13/cobra\tv1.10.2\ttrue\n"
				require.Equal(t, expected, stdout)
			},
		})
	})

	t.Run("Filters only indirect dependencies", func(t *testing.T) {
		check(t, testScenario{
			name:      "Filters only indirect dependencies",
			setupFile: true,
			args: []string{
				"--indirect",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				expected := "github.com/infinity6-ai/gox/submod\tv0.0.91\tfalse\n"
				require.Equal(t, expected, stdout)
			},
		})
	})

	t.Run("Reads from stdin with dash argument", func(t *testing.T) {
		check(t, testScenario{
			name:         "Reads from stdin with dash argument",
			stdinContent: sampleGomod,
			args: []string{
				"--direct",
				"--prefix", "github.com/infinity6-ai/gox",
				"-",
			},
			validate: func(t *testing.T, stdout string) {
				require.Equal(t, "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue\n", stdout)
			},
		})
	})

	t.Run("Returns empty output when no dependencies match prefix", func(t *testing.T) {
		check(t, testScenario{
			name:      "Returns empty output when no dependencies match prefix",
			setupFile: true,
			args: []string{
				"--prefix", "github.com/nonexistent/pkg",
				"{{FILE}}",
			},
			validate: func(t *testing.T, stdout string) {
				require.Empty(t, stdout)
			},
		})
	})

	t.Run("Returns error when file argument is missing", func(t *testing.T) {
		check(t, testScenario{
			name:        "Returns error when file argument is missing",
			args:        []string{},
			expectedErr: "accepts 1 arg(s), received 0",
		})
	})

	t.Run("Returns error when target file does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when target file does not exist",
			args: []string{
				"non_existent.mod",
			},
			expectedErr: "failed to read file",
		})
	})

	t.Run("Returns error when file content has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:           "Returns error when file content has invalid syntax",
			setupFile:      true,
			initialContent: "invalid go mod syntax {{{",
			args: []string{
				"{{FILE}}",
			},
			expectedErr: "failed to get module versions",
		})
	})
}
