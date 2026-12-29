package flowztkfszwrite_test

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszwrite"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type sampleUser struct {
	ID   int    `json:"id" csv:"id"`
	Name string `json:"name" csv:"name"`
}

func readLocalFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func readGzipLocalFile(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()

	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()

	data, err := io.ReadAll(gz)
	require.NoError(t, err)
	return string(data)
}

func TestUnitFszWriteRawChunks(t *testing.T) {
	type testScenario struct {
		name       string
		chunks     []flowziochunk.Chunk
		filename   string
		isGzip     bool
		expected   string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("flowztkfszwrite-chunks")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		in := sliceflowz.NewPipe(s.chunks, len(s.chunks))
		targetPath := filepathJoin(tmpDir, s.filename)
		targetUrl := urlz.MustParse("file://" + targetPath)

		writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[flowziochunk.Chunk]{
			Split: func(ctx context.Context, splitIndex int, tap []flowziochunk.Chunk) (*flowztkfszwrite.File[flowziochunk.Chunk], error) {
				return &flowztkfszwrite.File[flowziochunk.Chunk]{
					Url: targetUrl,
					Header: http.Header{
						"Content-Type": []string{"text/plain"},
					},
				}, nil
			},
		})

		stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Len(t, stats, 1)
		require.Equal(t, targetUrl.String(), stats[0].Url.String())
		require.True(t, stats[0].Size > 0)

		if s.isGzip {
			content := readGzipLocalFile(t, targetPath)
			require.Equal(t, s.expected, content)
		} else {
			content := readLocalFile(t, targetPath)
			require.Equal(t, s.expected, content)
		}
	}

	t.Run("uncompressed raw chunks", func(t *testing.T) {
		check(t, testScenario{
			name: "uncompressed raw chunks",
			chunks: []flowziochunk.Chunk{
				{Data: []byte("hello ")},
				{Data: []byte("world!")},
			},
			filename: "out.txt",
			isGzip:   false,
			expected: "hello world!",
		})
	})

	t.Run("gzip compressed raw chunks", func(t *testing.T) {
		check(t, testScenario{
			name: "gzip compressed raw chunks",
			chunks: []flowziochunk.Chunk{
				{Data: []byte("line 1\n")},
				{Data: []byte("line 2\n")},
			},
			filename: "out.txt.gz",
			isGzip:   true,
			expected: "line 1\nline 2\n",
		})
	})
}

func TestUnitFszWriteTypedRecords(t *testing.T) {
	type testScenario struct {
		name       string
		users      []sampleUser
		filename   string
		isGzip     bool
		contains   []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("flowztkfszwrite-records")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		in := sliceflowz.NewPipe(s.users, len(s.users))
		targetPath := filepathJoin(tmpDir, s.filename)
		targetUrl := urlz.MustParse("file://" + targetPath)

		writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[sampleUser]{
			Split: func(ctx context.Context, splitIndex int, tap []sampleUser) (*flowztkfszwrite.File[sampleUser], error) {
				return &flowztkfszwrite.File[sampleUser]{
					Url: targetUrl,
				}, nil
			},
		})

		stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Len(t, stats, 1)
		require.Equal(t, targetUrl.String(), stats[0].Url.String())
		require.True(t, stats[0].Size > 0)

		var content string
		if s.isGzip {
			content = readGzipLocalFile(t, targetPath)
		} else {
			content = readLocalFile(t, targetPath)
		}

		for _, sub := range s.contains {
			require.Contains(t, content, sub)
		}
	}

	t.Run("ndjson gzip format", func(t *testing.T) {
		check(t, testScenario{
			name: "ndjson gzip format",
			users: []sampleUser{
				{ID: 1, Name: "Alice"},
				{ID: 2, Name: "Bob"},
			},
			filename: "users.ndjson.gz",
			isGzip:   true,
			contains: []string{
				`"id":1`, `"name":"Alice"`,
				`"id":2`, `"name":"Bob"`,
			},
		})
	})

	t.Run("csv plain format", func(t *testing.T) {
		check(t, testScenario{
			name: "csv plain format",
			users: []sampleUser{
				{ID: 10, Name: "Charlie"},
				{ID: 20, Name: "Dave"},
			},
			filename: "users.csv",
			isGzip:   false,
			contains: []string{
				"10,Charlie",
				"20,Dave",
			},
		})
	})
}

func TestUnitFszWriteMultiSplit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("flowztkfszwrite-multisplit")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// 3 splits of 2 users each
	users := []sampleUser{
		{ID: 1, Name: "User1"},
		{ID: 2, Name: "User2"},
		{ID: 3, Name: "User3"},
		{ID: 4, Name: "User4"},
		{ID: 5, Name: "User5"},
		{ID: 6, Name: "User6"},
	}
	in := sliceflowz.NewPipe(users, 2)

	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[sampleUser]{
		Split: func(ctx context.Context, splitIndex int, tap []sampleUser) (*flowztkfszwrite.File[sampleUser], error) {
			path := filepathJoin(tmpDir, fmt.Sprintf("part-%05d.ndjson", splitIndex))
			return &flowztkfszwrite.File[sampleUser]{
				Url: urlz.MustParse("file://" + path),
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 2})
	require.NoError(t, err)
	require.Len(t, stats, 3)

	// Verify all 3 part files were created
	part0 := readLocalFile(t, filepathJoin(tmpDir, "part-00000.ndjson"))
	require.Contains(t, part0, `"id":1`)
	require.Contains(t, part0, `"id":2`)

	part1 := readLocalFile(t, filepathJoin(tmpDir, "part-00001.ndjson"))
	require.Contains(t, part1, `"id":3`)
	require.Contains(t, part1, `"id":4`)

	part2 := readLocalFile(t, filepathJoin(tmpDir, "part-00002.ndjson"))
	require.Contains(t, part2, `"id":5`)
	require.Contains(t, part2, `"id":6`)
}

func TestUnitFszWriteTapAndSkip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("flowztkfszwrite-tap")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	// Pipe with 1 non-empty split and 1 empty split
	in := flowz.Produce(flowz.BufferOptions{MaxBytes: 64 * 1024}, func(ctx context.Context, w flowz.PipeWriter[string]) error {
		_, err := w.SendSplits(ctx, []flowz.Split[string]{
			sliceflowz.NewSplit([]string{"apple", "banana", "cherry"}, true),
			sliceflowz.NewSplit([]string{}, true),
		})
		return err
	})

	var tappedLen []int
	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[string]{
		TapCount: 2,
		Split: func(ctx context.Context, splitIndex int, tap []string) (*flowztkfszwrite.File[string], error) {
			tappedLen = append(tappedLen, len(tap))
			if len(tap) == 0 {
				return nil, nil // skip empty split
			}
			path := filepathJoin(tmpDir, fmt.Sprintf("fruit-%s.txt", tap[0]))
			return &flowztkfszwrite.File[string]{
				Url: urlz.MustParse("file://" + path),
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, stats, 1) // only 1 file emitted, empty one skipped
	require.Contains(t, stats[0].Url.String(), "fruit-apple.txt")

	content := readLocalFile(t, filepathJoin(tmpDir, "fruit-apple.txt"))
	require.Equal(t, "apple\nbanana\ncherry\n", content)
}

func TestUnitFszWriteCustomSerializer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("flowztkfszwrite-custom")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	customEncoder := func(ctx context.Context, source flowziospec.Source[int], w io.Writer) error {
		buf := make([]int, 16)
		for {
			n, err := source(ctx, buf)
			for i := 0; i < n; i++ {
				if _, writeErr := fmt.Fprintf(w, "NUM:%d;", buf[i]); writeErr != nil {
					return writeErr
				}
			}
			if err != nil {
				break
			}
		}
		return nil
	}
	customSerial := flowzio.NewSerial(customEncoder)

	in := sliceflowz.NewPipe([]int{10, 20, 30}, 3)
	targetPath := filepathJoin(tmpDir, "custom.out")
	targetUrl := urlz.MustParse("file://" + targetPath)

	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[int]{
		Split: func(ctx context.Context, splitIndex int, tap []int) (*flowztkfszwrite.File[int], error) {
			return &flowztkfszwrite.File[int]{
				Url:        targetUrl,
				Serializer: customSerial,
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, stats, 1)

	content := readLocalFile(t, targetPath)
	require.Equal(t, "NUM:10;NUM:20;NUM:30;", content)
}

func TestUnitFszWriteErrorHandling(t *testing.T) {
	type testScenario struct {
		name        string
		suppress    bool
		expectError bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		in := sliceflowz.NewPipe([]string{"hello"}, 1)
		invalidUrl := &urlz.Url{Scheme: "unknownmock"}

		writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[string]{
			Split: func(ctx context.Context, splitIndex int, tap []string) (*flowztkfszwrite.File[string], error) {
				return &flowztkfszwrite.File[string]{
					Url: invalidUrl,
				}, nil
			},
			OnError: func(u *urlz.Url, err error) error {
				if s.suppress {
					return nil
				}
				return err
			},
		})

		stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		if s.expectError {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
			require.Empty(t, stats)
		}
	}

	t.Run("halt on error", func(t *testing.T) {
		check(t, testScenario{
			name:        "halt on error",
			suppress:    false,
			expectError: true,
		})
	})

	t.Run("suppress error and continue", func(t *testing.T) {
		check(t, testScenario{
			name:        "suppress error and continue",
			suppress:    true,
			expectError: false,
		})
	})
}

func TestUnitFszWriteCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // pre-cancelled context

	tmpDir := filez.CreateTempDir("flowztkfszwrite-cancel")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	in := sliceflowz.NewPipe([]string{"hello"}, 1)
	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[string]{
		Split: func(ctx context.Context, splitIndex int, tap []string) (*flowztkfszwrite.File[string], error) {
			return &flowztkfszwrite.File[string]{
				Url: urlz.MustParse("file://" + filepathJoin(tmpDir, "cancel.txt")),
			}, nil
		},
	})

	_, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.Error(t, err)
}

func TestUnitFszWriteEmptyPipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	in := sliceflowz.NewPipe([]string{}, 10)
	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[string]{
		Split: func(ctx context.Context, splitIndex int, tap []string) (*flowztkfszwrite.File[string], error) {
			return &flowztkfszwrite.File[string]{
				Url: urlz.MustParse("file:///tmp/shouldnotbecreated.txt"),
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Empty(t, stats)
}

func TestUnitFszWriteByteSlice(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("flowztkfszwrite-bytes")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	data := [][]byte{
		[]byte("raw byte chunk 1\n"),
		[]byte("raw byte chunk 2\n"),
	}
	in := sliceflowz.NewPipe(data, len(data))
	targetPath := filepathJoin(tmpDir, "bytes.txt.gz")
	targetUrl := urlz.MustParse("file://" + targetPath)

	writePipe := flowztkfszwrite.New(in, flowztkfszwrite.Options[[]byte]{
		Split: func(ctx context.Context, splitIndex int, tap [][]byte) (*flowztkfszwrite.File[[]byte], error) {
			return &flowztkfszwrite.File[[]byte]{
				Url: targetUrl,
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, stats, 1)

	content := readGzipLocalFile(t, targetPath)
	require.Equal(t, "raw byte chunk 1\nraw byte chunk 2\n", content)
}

func filepathJoin(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		clean = append(clean, strings.Trim(p, "/"))
	}
	return "/" + strings.Join(clean, "/")
}
