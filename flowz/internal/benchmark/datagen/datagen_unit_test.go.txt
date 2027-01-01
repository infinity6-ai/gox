package main_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	. "github.com/infinity6-ai/gox/flowz/internal/benchmark/datagen"
	"github.com/stretchr/testify/require"
)

func TestUnitDatagenGenerateFormats(t *testing.T) {
	type testScenario struct {
		format        Format
		targetSize    int64
		seed          int64
		validateLines func(t *testing.T, data []byte)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		var buf bytes.Buffer

		written, err := Generate(ctx, &buf, Options{
			TargetSizeBytes: s.targetSize,
			Format:          s.format,
			Seed:            s.seed,
		})
		require.NoError(t, err)
		require.GreaterOrEqual(t, written, s.targetSize)
		require.Equal(t, int64(buf.Len()), written)

		if s.validateLines != nil {
			s.validateLines(t, buf.Bytes())
		}
	}

	t.Run("generates valid plain text format with words per line", func(t *testing.T) {
		check(t, testScenario{
			format:     FormatText,
			targetSize: 2048,
			seed:       123,
			validateLines: func(t *testing.T, data []byte) {
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				require.NotEmpty(t, lines)
				for _, line := range lines {
					words := strings.Fields(line)
					require.NotEmpty(t, words)
					require.GreaterOrEqual(t, len(words), 10)
				}
			},
		})
	})

	t.Run("generates valid csv format with header and records", func(t *testing.T) {
		check(t, testScenario{
			format:     FormatCSV,
			targetSize: 4096,
			seed:       456,
			validateLines: func(t *testing.T, data []byte) {
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				require.Greater(t, len(lines), 2)
				require.Equal(t, "timestamp,level,service,message,status_code,duration_ms", lines[0])

				for _, line := range lines[1:] {
					cols := strings.Split(line, ",")
					require.GreaterOrEqual(t, len(cols), 6)
				}
			},
		})
	})

	t.Run("generates valid ndjson format with parseable json objects", func(t *testing.T) {
		check(t, testScenario{
			format:     FormatNDJSON,
			targetSize: 4096,
			seed:       789,
			validateLines: func(t *testing.T, data []byte) {
				lines := strings.Split(strings.TrimSpace(string(data)), "\n")
				require.NotEmpty(t, lines)

				for _, line := range lines {
					var rec LogRecord
					err := json.Unmarshal([]byte(line), &rec)
					require.NoError(t, err)
					require.NotEmpty(t, rec.Timestamp)
					require.NotEmpty(t, rec.Level)
					require.NotEmpty(t, rec.Service)
					require.NotEmpty(t, rec.Message)
					require.Greater(t, rec.StatusCode, 0)
				}
			},
		})
	})
}

func TestUnitDatagenDeterminism(t *testing.T) {
	type testScenario struct {
		format Format
		seed   int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var buf1 bytes.Buffer
		n1, err1 := Generate(ctx, &buf1, Options{
			TargetSizeBytes: 1024,
			Format:          s.format,
			Seed:            s.seed,
		})
		require.NoError(t, err1)

		var buf2 bytes.Buffer
		n2, err2 := Generate(ctx, &buf2, Options{
			TargetSizeBytes: 1024,
			Format:          s.format,
			Seed:            s.seed,
		})
		require.NoError(t, err2)

		require.Equal(t, n1, n2)
		require.Equal(t, buf1.Bytes(), buf2.Bytes())

		var buf3 bytes.Buffer
		_, err3 := Generate(ctx, &buf3, Options{
			TargetSizeBytes: 1024,
			Format:          s.format,
			Seed:            s.seed + 999,
		})
		require.NoError(t, err3)
		require.NotEqual(t, buf1.Bytes(), buf3.Bytes())
	}

	t.Run("text format is strictly deterministic by seed", func(t *testing.T) {
		check(t, testScenario{
			format: FormatText,
			seed:   42,
		})
	})

	t.Run("csv format is strictly deterministic by seed", func(t *testing.T) {
		check(t, testScenario{
			format: FormatCSV,
			seed:   101,
		})
	})

	t.Run("ndjson format is strictly deterministic by seed", func(t *testing.T) {
		check(t, testScenario{
			format: FormatNDJSON,
			seed:   202,
		})
	})
}

func TestUnitDatagenErrors(t *testing.T) {
	type testScenario struct {
		opts   Options
		errMsg string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		var buf bytes.Buffer

		_, err := Generate(ctx, &buf, s.opts)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.errMsg)
	}

	t.Run("fails when target size is zero or negative", func(t *testing.T) {
		check(t, testScenario{
			opts: Options{
				TargetSizeBytes: 0,
				Format:          FormatText,
			},
			errMsg: "target size must be greater than 0",
		})
	})

	t.Run("fails when format is unknown", func(t *testing.T) {
		check(t, testScenario{
			opts: Options{
				TargetSizeBytes: 100,
				Format:          Format("parquet"),
			},
			errMsg: "unsupported format \"parquet\"",
		})
	})

	t.Run("respects context cancellation", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		var buf bytes.Buffer
		_, err := Generate(ctx, &buf, Options{
			TargetSizeBytes: 100 * 1024 * 1024,
			Format:          FormatText,
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "context cancelled")
	})
}
