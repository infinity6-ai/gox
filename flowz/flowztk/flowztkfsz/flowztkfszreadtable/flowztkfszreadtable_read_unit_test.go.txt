package flowztkfszreadtable_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziotext"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

type record struct {
	ID   string `json:"id"`
	City string `json:"city"`
}

func writeGzipFile(t *testing.T, path string, content []byte) {
	t.Helper()
	require.NoError(t, filez.CreateParentDirs(path))
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, err := gw.Write(content)
	require.NoError(t, err)
	require.NoError(t, gw.Close())
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0644))
}

func TestUnitReadTablePartitioned(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszreadtable-part-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// Setup Hive partitioned structure:
	// tmpDir/year=2026/month=12/part1.ndjson
	// tmpDir/year=2026/month=11/part2.ndjson
	part1Path := filepath.Join(tmpDir, "year=2026", "month=12", "part1.ndjson")
	require.NoError(t, filez.CreateParentDirs(part1Path))
	require.NoError(t, os.WriteFile(part1Path, []byte("{\"id\":\"1\",\"city\":\"NY\"}\n{\"id\":\"2\",\"city\":\"LA\"}\n"), 0644))

	part2Path := filepath.Join(tmpDir, "year=2026", "month=11", "part2.ndjson")
	require.NoError(t, filez.CreateParentDirs(part2Path))
	require.NoError(t, os.WriteFile(part2Path, []byte("{\"id\":\"3\",\"city\":\"SF\"}\n"), 0644))

	tableUrl, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	type testScenario struct {
		opts          flowztkfszreadtable.Options[record]
		expectedIDs   []string
		expectedYears map[string]string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pipe := flowztkfszreadtable.Read[record](tableUrl, s.opts)
		require.NotNil(t, pipe)

		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.NoError(t, err)

		var ids []string
		years := make(map[string]string)
		for _, el := range items {
			ids = append(ids, el.Element.ID)
			require.NotNil(t, el.File)
			require.NotNil(t, el.File.Parts)
			require.NotNil(t, el.File.Suffix)
			years[el.Element.ID] = el.File.Parts.Get("year")
		}

		require.ElementsMatch(t, s.expectedIDs, ids)
		for id, expectedYear := range s.expectedYears {
			require.Equal(t, expectedYear, years[id])
		}
	}

	t.Run("Reads all partitioned files and attaches partition values", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszreadtable.Options[record]{
				BatchSize: 10,
			},
			expectedIDs: []string{"1", "2", "3"},
			expectedYears: map[string]string{
				"1": "2026",
				"2": "2026",
				"3": "2026",
			},
		})
	})
}

func TestUnitReadTableFilterAndPrune(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszreadtable-filter-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// Structure:
	// tmpDir/dt=2025/data.ndjson -> id 1
	// tmpDir/dt=2026/data.ndjson -> id 2
	// tmpDir/dt=2026/skip.ndjson -> id 3
	f2025 := filepath.Join(tmpDir, "dt=2025", "data.ndjson")
	require.NoError(t, filez.CreateParentDirs(f2025))
	require.NoError(t, os.WriteFile(f2025, []byte("{\"id\":\"1\",\"city\":\"A\"}\n"), 0644))

	f2026Data := filepath.Join(tmpDir, "dt=2026", "data.ndjson")
	require.NoError(t, filez.CreateParentDirs(f2026Data))
	require.NoError(t, os.WriteFile(f2026Data, []byte("{\"id\":\"2\",\"city\":\"B\"}\n"), 0644))

	f2026Skip := filepath.Join(tmpDir, "dt=2026", "skip.ndjson")
	require.NoError(t, os.WriteFile(f2026Skip, []byte("{\"id\":\"3\",\"city\":\"C\"}\n"), 0644))

	tableUrl, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	type testScenario struct {
		filter      func(ctx context.Context, f *flowztkfszreadtable.File) (bool, error)
		expectedIDs []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pipe := flowztkfszreadtable.Read[record](tableUrl, flowztkfszreadtable.Options[record]{
			Filter: s.filter,
		})
		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.NoError(t, err)

		var ids []string
		for _, el := range items {
			ids = append(ids, el.Element.ID)
		}
		require.ElementsMatch(t, s.expectedIDs, ids)
	}

	t.Run("Prunes directory partition via ErrSkipDir", func(t *testing.T) {
		check(t, testScenario{
			filter: func(ctx context.Context, f *flowztkfszreadtable.File) (bool, error) {
				if f.Stat.Typ == fsz.TypDir && f.Parts.Get("dt") == "2025" {
					return true, fsz.ErrSkipDir
				}
				return false, nil
			},
			expectedIDs: []string{"2", "3"},
		})
	})

	t.Run("Omits specific files via omit true", func(t *testing.T) {
		check(t, testScenario{
			filter: func(ctx context.Context, f *flowztkfszreadtable.File) (bool, error) {
				if f.Stat.Typ == fsz.TypDir && f.Parts.Get("dt") == "2025" {
					return true, fsz.ErrSkipDir
				}
				if f.Stat.Typ == fsz.TypFile && f.Suffix != nil && strings.Contains(f.Suffix.String(), "skip.ndjson") {
					return true, nil
				}
				return false, nil
			},
			expectedIDs: []string{"2"},
		})
	})
}

func TestUnitReadTableFormats(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszreadtable-formats-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// 1. Unpartitioned flat file
	flatFile := filepath.Join(tmpDir, "flat.ndjson")
	require.NoError(t, os.WriteFile(flatFile, []byte("{\"id\":\"10\",\"city\":\"Flat\"}\n"), 0644))

	// 2. Gzip-compressed ndjson file
	gzFile := filepath.Join(tmpDir, "compressed.ndjson.gz")
	writeGzipFile(t, gzFile, []byte("{\"id\":\"20\",\"city\":\"Gz\"}\n{\"id\":\"21\",\"city\":\"Gz2\"}\n"))

	tableUrl, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	type testScenario struct {
		filter      func(ctx context.Context, f *flowztkfszreadtable.File) (bool, error)
		deserial    func(ctx context.Context, f *flowztkfszreadtable.File) (*flowzio.Deserializer[record], error)
		expectedIDs []string
		checkParts  bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pipe := flowztkfszreadtable.Read[record](tableUrl, flowztkfszreadtable.Options[record]{
			Filter:   s.filter,
			Deserial: s.deserial,
		})
		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.NoError(t, err)

		var ids []string
		for _, el := range items {
			ids = append(ids, el.Element.ID)
			if s.checkParts {
				require.Equal(t, 0, el.File.Parts.PartsLen())
				require.NotEmpty(t, el.File.Suffix.String())
			}
		}
		require.ElementsMatch(t, s.expectedIDs, ids)
	}

	t.Run("Auto-detects and decodes Gzip and uncompressed files", func(t *testing.T) {
		check(t, testScenario{
			expectedIDs: []string{"10", "20", "21"},
			checkParts:  true,
		})
	})

	t.Run("Custom Deserial handles custom format parsing", func(t *testing.T) {
		// Write a raw pipe-delimited text file
		customFile := filepath.Join(tmpDir, "custom.txt")
		require.NoError(t, os.WriteFile(customFile, []byte("99|CustomCity\n"), 0644))

		check(t, testScenario{
			filter: func(ctx context.Context, f *flowztkfszreadtable.File) (bool, error) {
				if f.Stat.Typ == fsz.TypFile && f.Suffix != nil && f.Suffix.String() == "custom.txt" {
					return false, nil
				}
				return true, nil // omit others
			},
			deserial: func(ctx context.Context, f *flowztkfszreadtable.File) (*flowzio.Deserializer[record], error) {
				// Use lines decoder and convert to record
				textCoder := flowziotext.NewCoder[string]()
				lineDeserializer := flowzio.NewDeserial(textCoder.Decoder)
				_ = lineDeserializer

				customDecoder := func(r io.Reader) (flowziospec.StreamDecoder[record], error) {
					baseStream, err := flowziotext.NewCoder[string]().Decoder(r)
					if err != nil {
						return nil, fmt.Errorf("custom text decoder: %w", err)
					}
					return &customRecordStream{inner: baseStream}, nil
				}
				return flowzio.NewDeserial(customDecoder), nil
			},
			expectedIDs: []string{"99"},
		})
	})
}

type customRecordStream struct {
	inner flowziospec.StreamDecoder[string]
}

func (c *customRecordStream) Read(ctx context.Context, values []record) (int, error) {
	lines := make([]string, len(values))
	n, err := c.inner.Read(ctx, lines)
	for i := 0; i < n; i++ {
		parts := strings.Split(lines[i], "|")
		id := parts[0]
		city := ""
		if len(parts) > 1 {
			city = parts[1]
		}
		values[i] = record{ID: id, City: city}
	}
	return n, err
}

func (c *customRecordStream) Close() error {
	return c.inner.Close()
}

func TestUnitReadTableErrorHandling(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszreadtable-err-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// 1. Valid file
	validFile := filepath.Join(tmpDir, "valid.ndjson")
	require.NoError(t, os.WriteFile(validFile, []byte("{\"id\":\"1\",\"city\":\"OK\"}\n"), 0644))

	// 2. Corrupted JSON file
	corruptFile := filepath.Join(tmpDir, "corrupt.ndjson")
	require.NoError(t, os.WriteFile(corruptFile, []byte("{invalid json}\n"), 0644))

	tableUrl, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	t.Run("Suppresses error and continues when OnError returns nil", func(t *testing.T) {
		var errorReported bool
		pipe := flowztkfszreadtable.Read[record](tableUrl, flowztkfszreadtable.Options[record]{
			OnError: func(f *flowztkfszreadtable.File, err error) error {
				if f != nil && f.Suffix != nil && f.Suffix.String() == "corrupt.ndjson" {
					errorReported = true
					return nil // suppress error
				}
				return err
			},
		})

		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.NoError(t, err)
		require.True(t, errorReported)
		require.Len(t, items, 1)
		require.Equal(t, "1", items[0].Element.ID)
	})

	t.Run("Halts execution when OnError is nil or returns error", func(t *testing.T) {
		pipe := flowztkfszreadtable.Read[record](tableUrl, flowztkfszreadtable.Options[record]{
			OnError: nil, // Default: halt on error
		})

		_, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.Error(t, err)
	})

	t.Run("Empty table directory returns EOF with zero elements", func(t *testing.T) {
		emptyDir := filez.CreateTempDir("flowztkfszreadtable-empty")
		defer os.RemoveAll(emptyDir)
		emptyUrl, parseErr := urlz.Parse("file://" + emptyDir)
		require.NoError(t, parseErr)

		pipe := flowztkfszreadtable.Read[record](emptyUrl, flowztkfszreadtable.Options[record]{})
		items, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.NoError(t, err)
		require.Empty(t, items)
	})

	t.Run("Nil URL returns error on pull", func(t *testing.T) {
		pipe := flowztkfszreadtable.Read[record](nil, flowztkfszreadtable.Options[record]{})
		_, err := flowztkcollect.Collect(ctx, pipe, scheduler.Options{})
		require.Error(t, err)
	})
}
