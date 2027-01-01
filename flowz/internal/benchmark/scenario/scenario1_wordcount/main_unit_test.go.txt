package main_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/infinity6-ai/gox/flowz/internal/benchmark/scenario/scenario1_wordcount"
	"github.com/stretchr/testify/require"
)

func TestUnitScenario1WordCountPipeline(t *testing.T) {
	type testScenario struct {
		inputText string
		topN      int
		routines  int
		expected  []WordCount
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		r := strings.NewReader(s.inputText)

		results, duration, err := RunPipeline(ctx, r, PipelineOptions{
			TopN:     s.topN,
			Routines: s.routines,
		})
		require.NoError(t, err)
		require.Greater(t, duration, int64(0))
		require.Equal(t, s.expected, results)
	}

	t.Run("counts and ranks words correctly with tie-breaker", func(t *testing.T) {
		check(t, testScenario{
			inputText: "apple banana apple cherry banana apple date",
			topN:      3,
			routines:  2,
			expected: []WordCount{
				{Word: "apple", Count: 3},
				{Word: "banana", Count: 2},
				{Word: "cherry", Count: 1}, // cherry before date due to alphabetical tie-breaker
			},
		})
	})

	t.Run("handles multi-line text and case normalization", func(t *testing.T) {
		check(t, testScenario{
			inputText: "Flowz Pipeline\nflowz stream\nFLOWZ buffer",
			topN:      2,
			routines:  2,
			expected: []WordCount{
				{Word: "flowz", Count: 3},
				{Word: "buffer", Count: 1},
			},
		})
	})
}

func TestUnitScenario1WordCountCLI(t *testing.T) {
	type testScenario struct {
		args        []string
		stdin       string
		expectError bool
		errContains string
		verify      func(t *testing.T, stdout, stderr string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		inBuf := bytes.NewBufferString(s.stdin)
		var outBuf bytes.Buffer
		var errBuf bytes.Buffer

		cmd := Prepare(ctx, PrepareOptions{
			In:  inBuf,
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

	t.Run("fails when input file is missing", func(t *testing.T) {
		check(t, testScenario{
			args:        []string{},
			expectError: true,
			errContains: "input file path required",
		})
	})

	t.Run("reads from stdin and outputs tsv", func(t *testing.T) {
		check(t, testScenario{
			args:  []string{"-", "--top", "2"},
			stdin: "alpha beta alpha gamma alpha beta",
			verify: func(t *testing.T, stdout, stderr string) {
				require.Contains(t, stdout, "alpha\t3\n")
				require.Contains(t, stdout, "beta\t2\n")
				require.NotContains(t, stdout, "gamma")
				require.Contains(t, stderr, "[flowz] Monotonic average duration:")
			},
		})
	})

	t.Run("reads from file and writes to output file", func(t *testing.T) {
		tmpDir := t.TempDir()
		inputFile := filepath.Join(tmpDir, "input.txt")
		outputFile := filepath.Join(tmpDir, "output.tsv")

		err := os.WriteFile(inputFile, []byte("cat dog cat bird cat dog"), 0644)
		require.NoError(t, err)

		check(t, testScenario{
			args: []string{inputFile, "--output", outputFile, "--top", "10", "--runs", "2", "--warmup"},
			verify: func(t *testing.T, stdout, stderr string) {
				require.Empty(t, stdout)
				require.Contains(t, stderr, "Run 1/2:")
				require.Contains(t, stderr, "Run 2/2:")

				content, err := os.ReadFile(outputFile)
				require.NoError(t, err)
				require.Equal(t, "cat\t3\ndog\t2\nbird\t1\n", string(content))
			},
		})
	})
}
