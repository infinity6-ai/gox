package main_test

import . "github.com/infinity6-ai/gox/flowz/internal/sample/wordcount/main"

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type delayedReader struct {
	io.Reader
	delay time.Duration
	once  bool
}

func (d *delayedReader) Read(p []byte) (int, error) {
	if !d.once {
		d.once = true
		time.Sleep(d.delay)
	}
	return d.Reader.Read(p)
}

func TestUnitMainWordCountStdin(t *testing.T) {
	type testScenario struct {
		name         string
		stdinText    string
		args         []string
		expectSubstr []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		inBuf := bytes.NewBufferString(s.stdinText)
		var outBuf bytes.Buffer

		cmd := Prepare(ctx, PrepareOptions{
			In:  inBuf,
			Out: &outBuf,
		})
		cmd.SetArgs(s.args)

		err := cmd.ExecuteContext(ctx)
		require.NoError(t, err)

		outStr := outBuf.String()
		for _, sub := range s.expectSubstr {
			require.Contains(t, outStr, sub)
		}
	}

	t.Run("fails when required argument is missing", func(t *testing.T) {
		ctx := context.Background()
		cmd := Prepare(ctx, PrepareOptions{})
		cmd.SetArgs([]string{}) // 0 arguments
		err := cmd.ExecuteContext(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "accepts 1 arg(s), received 0")
	})

	t.Run("counts words from stdin with default text format", func(t *testing.T) {
		check(t, testScenario{
			name:      "counts words from stdin with default text format",
			stdinText: "hello world hello flowz world",
			args:      []string{"-"},
			expectSubstr: []string{
				"hello", "2",
				"world", "2",
				"flowz", "1",
			},
		})
	})

	t.Run("formats output as json", func(t *testing.T) {
		check(t, testScenario{
			name:      "formats output as json",
			stdinText: "apple orange apple",
			args:      []string{"-", "-f", "json"},
			expectSubstr: []string{
				`"word": "apple"`,
				`"count": 2`,
				`"word": "orange"`,
				`"count": 1`,
			},
		})
	})

	t.Run("formats output as csv", func(t *testing.T) {
		check(t, testScenario{
			name:      "formats output as csv",
			stdinText: "apple orange apple",
			args:      []string{"-", "-f", "csv"},
			expectSubstr: []string{
				"word,count",
				"apple,2",
				"orange,1",
			},
		})
	})
}

func TestUnitMainWordCountFile(t *testing.T) {
	type testScenario struct {
		name         string
		fileContent  string
		args         []string
		expectSubstr []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "input.txt")
		err := os.WriteFile(filePath, []byte(s.fileContent), 0644)
		require.NoError(t, err)

		var outBuf bytes.Buffer
		cmd := Prepare(ctx, PrepareOptions{
			Out: &outBuf,
		})

		args := append([]string{filePath}, s.args...)
		cmd.SetArgs(args)

		err = cmd.ExecuteContext(ctx)
		require.NoError(t, err)

		outStr := outBuf.String()
		for _, sub := range s.expectSubstr {
			require.Contains(t, outStr, sub)
		}
	}

	t.Run("reads text file from disk and outputs wordcount csv", func(t *testing.T) {
		check(t, testScenario{
			name:        "reads text file from disk and outputs wordcount csv",
			fileContent: "data pipeline data data",
			args:        []string{"-f", "csv"},
			expectSubstr: []string{
				"word,count",
				"data,3",
				"pipeline,1",
			},
		})
	})
}
