package main_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	. "github.com/infinity6-ai/gox/flowz/internal/benchmark/datagen"
	"github.com/stretchr/testify/require"
)

func TestUnitMainDatagenCLI(t *testing.T) {
	type testScenario struct {
		args        []string
		expectError bool
		errContains string
		verify      func(t *testing.T, stdout, stderr string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var outBuf bytes.Buffer
		var errBuf bytes.Buffer

		cmd := Prepare(ctx, PrepareOptions{
			Out: &outBuf,
			Err: &errBuf,
		})
		cmd.SetArgs(s.args)

		err := cmd.ExecuteContext(ctx)
		if s.expectError {
			require.Error(t, err)
			if s.errContains != "" {
				require.Contains(t, err.Error(), s.errContains)
			}
			return
		}

		require.NoError(t, err)
		if s.verify != nil {
			s.verify(t, outBuf.String(), errBuf.String())
		}
	}

	t.Run("fails when size-mb is invalid", func(t *testing.T) {
		check(t, testScenario{
			args:        []string{"--size-mb", "0"},
			expectError: true,
			errContains: "size-mb must be greater than 0",
		})
	})

	t.Run("fails when format is unsupported", func(t *testing.T) {
		check(t, testScenario{
			args:        []string{"--format", "avro"},
			expectError: true,
			errContains: "unsupported format \"avro\"",
		})
	})

	t.Run("streams output to stdout when out is not set", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"--size-mb", "1", "--format", "text"},
			verify: func(t *testing.T, stdout, stderr string) {
				require.GreaterOrEqual(t, len(stdout), 1024*1024)
				require.Empty(t, stderr)
			},
		})
	})

	t.Run("writes to file when out flag is specified", func(t *testing.T) {
		tmpDir := t.TempDir()
		targetFile := filepath.Join(tmpDir, "custom_dataset.csv")

		check(t, testScenario{
			args: []string{"--size-mb", "1", "--format", "csv", "--out", targetFile},
			verify: func(t *testing.T, stdout, stderr string) {
				require.Contains(t, stderr, "Generated")
				require.Contains(t, stderr, targetFile)

				info, err := os.Stat(targetFile)
				require.NoError(t, err)
				require.GreaterOrEqual(t, info.Size(), int64(1024*1024))
			},
		})
	})

	t.Run("writes to directory with dataset.ext when out-dir flag is specified", func(t *testing.T) {
		tmpDir := t.TempDir()
		outDir := filepath.Join(tmpDir, "bench_data")

		check(t, testScenario{
			args: []string{"--size-mb", "1", "--format", "ndjson", "--out-dir", outDir},
			verify: func(t *testing.T, stdout, stderr string) {
				expectedFile := filepath.Join(outDir, "dataset.ndjson")
				require.Contains(t, stderr, expectedFile)

				info, err := os.Stat(expectedFile)
				require.NoError(t, err)
				require.GreaterOrEqual(t, info.Size(), int64(1024*1024))
			},
		})
	})
}
