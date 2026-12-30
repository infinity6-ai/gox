package flowztkfszreadchunk_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

func mockReader(ctx context.Context, u *urlz.Url) (io.ReadCloser, http.Header, error) {
	if u == nil {
		return nil, nil, errors.New("nil url")
	}
	content := strings.TrimPrefix(u.Path.String(), "/") // Use path as mock content
	if content == "error" {
		return nil, nil, errors.New("mock open error")
	}
	if content == "notfound" {
		return nil, nil, fsz.ErrNotFound
	}
	h := http.Header{}
	h.Set("X-Mock-File", content)
	return io.NopCloser(strings.NewReader(content)), h, nil
}

func TestUnitChunkBasic(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///hello")
	u2 := urlz.MustParse("file:///world")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 2,
		Reader:    mockReader,
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	// "hello" -> "he", "ll", "o"
	// "world" -> "wo", "rl", "d"
	require.Len(t, chunks, 6)

	require.Equal(t, u1, chunks[0].Url)
	require.Equal(t, []byte("he"), chunks[0].Data)
	require.Equal(t, 0, chunks[0].Index)
	require.Equal(t, int64(0), chunks[0].Offset)
	require.False(t, chunks[0].IsLast)

	require.Equal(t, u1, chunks[1].Url)
	require.Equal(t, []byte("ll"), chunks[1].Data)
	require.Equal(t, 1, chunks[1].Index)
	require.Equal(t, int64(2), chunks[1].Offset)
	require.False(t, chunks[1].IsLast)

	require.Equal(t, u1, chunks[2].Url)
	require.Equal(t, []byte("o"), chunks[2].Data)
	require.Equal(t, 2, chunks[2].Index)
	require.Equal(t, int64(4), chunks[2].Offset)
	require.True(t, chunks[2].IsLast)

	require.Equal(t, u2, chunks[3].Url)
	require.Equal(t, []byte("wo"), chunks[3].Data)
	require.Equal(t, 0, chunks[3].Index)
	require.Equal(t, int64(0), chunks[3].Offset)
	require.False(t, chunks[3].IsLast)

	require.Equal(t, u2, chunks[5].Url)
	require.Equal(t, []byte("d"), chunks[5].Data)
	require.Equal(t, 2, chunks[5].Index)
	require.Equal(t, int64(4), chunks[5].Offset)
	require.True(t, chunks[5].IsLast)
}

func TestUnitChunkExactBoundary(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///1234") // length 4, chunk size 2 -> exactly 2 chunks

	in := sliceflowz.NewPipe([]*urlz.Url{u1}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 2,
		Reader:    mockReader,
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 2)
	require.Equal(t, []byte("12"), chunks[0].Data)
	require.False(t, chunks[0].IsLast)

	require.Equal(t, []byte("34"), chunks[1].Data)
	require.True(t, chunks[1].IsLast)
}

func TestUnitChunkEmptyFile(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///") // length 0

	in := sliceflowz.NewPipe([]*urlz.Url{u1}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 2,
		Reader:    mockReader,
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)
	require.Empty(t, chunks) // 0-byte file yields 0 chunks
}

func TestUnitChunkOnErrorSkip(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///error")
	u2 := urlz.MustParse("file:///ok")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 4,
		Reader:    mockReader,
		OnError: func(u *urlz.Url, err error) error {
			return nil // suppress and skip
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 1)
	require.Equal(t, []byte("ok"), chunks[0].Data)
	require.Equal(t, u2, chunks[0].Url)
	require.True(t, chunks[0].IsLast)
}

func TestUnitChunkOnErrorHalt(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///ok")
	u2 := urlz.MustParse("file:///error")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 4,
		Reader:    mockReader,
	} // OnError is nil, defaults to halt

	p := flowztkfszreadchunk.New(in, opts)
	_, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "mock open error")
}

func TestUnitChunkBytes(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///a")
	u2 := urlz.MustParse("file:///b")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 2,
		Reader:    mockReader,
	}

	chunks := flowztkfszreadchunk.New(in, opts)
	p := flowztkmap.Map(chunks, func(c flowztkfszreadchunk.Chunk) []byte {
		return c.Data
	})
	bytesList, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, bytesList, 2)
	require.Equal(t, []byte("a"), bytesList[0])
	require.Equal(t, []byte("b"), bytesList[1])
}

func TestUnitChunkFromStat(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///file1")
	u2 := urlz.MustParse("file:///file2")

	stats := []*fsz.FileStat{
		{Url: u1, Typ: fsz.TypFile},
		{Url: u2, Typ: fsz.TypFile},
	}

	in := sliceflowz.NewPipe(stats, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 6,
		Reader:    mockReader,
	}

	urls := flowztkmap.Map(in, func(s *fsz.FileStat) *urlz.Url {
		if s == nil {
			return nil
		}
		return s.Url
	})
	p := flowztkfszreadchunk.New(urls, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 2)
	require.Equal(t, []byte("file1"), chunks[0].Data)
	require.Equal(t, []byte("file2"), chunks[1].Data)
}

func TestUnitChunkNilUrls(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///a")

	in := sliceflowz.NewPipe([]*urlz.Url{nil, u1, nil}, 3)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 2,
		Reader:    mockReader,
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 1)
	require.Equal(t, []byte("a"), chunks[0].Data)
}

type upperReadCloser struct {
	r io.ReadCloser
}

func (u upperReadCloser) Read(p []byte) (int, error) {
	n, err := u.r.Read(p)
	for i := 0; i < n; i++ {
		if p[i] >= 'a' && p[i] <= 'z' {
			p[i] -= 32
		}
	}
	return n, err
}

func (u upperReadCloser) Close() error {
	return u.r.Close()
}

func TestUnitChunkOnLoadHeadersAndDecorate(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///hello")

	in := sliceflowz.NewPipe([]*urlz.Url{u1}, 1)

	var inspectedHeader string
	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    mockReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			inspectedHeader = headers.Get("X-Mock-File")
			return upperReadCloser{r: rc}, nil
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Equal(t, "hello", inspectedHeader)
	require.Len(t, chunks, 1)
	require.Equal(t, []byte("HELLO"), chunks[0].Data)
}

func TestUnitChunkOnLoadSkipFound(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///skipme")
	u2 := urlz.MustParse("file:///keepme")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    mockReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			if strings.Contains(u.Path.String(), "skipme") {
				return nil, nil // Skip this file
			}
			return rc, nil
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 1)
	require.Equal(t, []byte("keepme"), chunks[0].Data)
}

func TestUnitChunkOnLoadNotFoundSkip(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///notfound")
	u2 := urlz.MustParse("file:///ok")

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)

	onErrorCalled := false
	onLoadNotFoundCalled := false

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    mockReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			if rc == nil {
				onLoadNotFoundCalled = true
				return nil, nil // Skip missing file without calling OnError
			}
			return rc, nil
		},
		OnError: func(u *urlz.Url, err error) error {
			onErrorCalled = true
			return err
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.True(t, onLoadNotFoundCalled)
	require.False(t, onErrorCalled, "OnError must NOT be called for missing files handled by OnLoad")
	require.Len(t, chunks, 1)
	require.Equal(t, []byte("ok"), chunks[0].Data)
}

func TestUnitChunkOnLoadNotFoundFallback(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///notfound")

	in := sliceflowz.NewPipe([]*urlz.Url{u1}, 1)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    mockReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			if rc == nil {
				// Provide fallback content for missing file
				return io.NopCloser(strings.NewReader("fallback-data")), nil
			}
			return rc, nil
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 2)
	require.Equal(t, []byte("fallback-d"), chunks[0].Data)
	require.Equal(t, []byte("ata"), chunks[1].Data)
}

func TestUnitChunkOnLoadNotFoundHalt(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///notfound")

	in := sliceflowz.NewPipe([]*urlz.Url{u1}, 1)

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    mockReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			if rc == nil {
				return nil, errors.New("required file not found")
			}
			return rc, nil
		},
	}

	p := flowztkfszreadchunk.New(in, opts)
	_, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "required file not found")
}

type trackCloser struct {
	io.Reader
	closed bool
}

func (t *trackCloser) Close() error {
	t.closed = true
	return nil
}

func TestUnitChunkDeferzClosesOnSkipAndError(t *testing.T) {
	ctx := context.Background()
	u1 := urlz.MustParse("file:///skip")
	u2 := urlz.MustParse("file:///error")

	var tc1, tc2 *trackCloser

	customReader := func(ctx context.Context, u *urlz.Url) (io.ReadCloser, http.Header, error) {
		if strings.Contains(u.Path.String(), "skip") {
			tc1 = &trackCloser{Reader: strings.NewReader("skip-content")}
			return tc1, http.Header{}, nil
		}
		tc2 = &trackCloser{Reader: strings.NewReader("error-content")}
		return tc2, http.Header{}, nil
	}

	opts := flowztkfszreadchunk.Options{
		ChunkSize: 10,
		Reader:    customReader,
		OnLoad: func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error) {
			if strings.Contains(u.Path.String(), "skip") {
				return nil, nil // skip -> deferz must close tc1
			}
			return nil, errors.New("abort on load") // error -> deferz must close tc2
		},
		OnError: func(u *urlz.Url, err error) error {
			return nil // suppress error so pipeline completes
		},
	}

	in := sliceflowz.NewPipe([]*urlz.Url{u1, u2}, 2)
	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)
	require.Empty(t, chunks)

	require.NotNil(t, tc1)
	require.True(t, tc1.closed, "deferz must have closed tc1 when OnLoad returned (nil, nil)")

	require.NotNil(t, tc2)
	require.True(t, tc2.closed, "deferz must have closed tc2 when OnLoad returned an error")
}

func TestUnitChunkRealFszRead(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszreadchunk-test")
	defer os.RemoveAll(tmpDir)

	filePath := filepath.Join(tmpDir, "real_test.txt")
	require.NoError(t, os.WriteFile(filePath, []byte("abcdefghij"), 0644))

	u := urlz.MustParse("file://" + filePath)
	ctx := context.Background()

	in := sliceflowz.NewPipe([]*urlz.Url{u}, 1)

	// Reader is nil -> exercises fsz.Read end-to-end
	opts := flowztkfszreadchunk.Options{
		ChunkSize: 4,
	}

	p := flowztkfszreadchunk.New(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 3)
	require.Equal(t, []byte("abcd"), chunks[0].Data)
	require.Equal(t, []byte("efgh"), chunks[1].Data)
	require.Equal(t, []byte("ij"), chunks[2].Data)
	require.True(t, chunks[2].IsLast)
}

func TestUnitChunkImplementsChunkData(t *testing.T) {
	chunk := flowztkfszreadchunk.Chunk{
		Url: urlz.MustParse("file:///test.txt"),
		Chunk: flowziochunk.Chunk{
			Data: []byte("promoted-chunk-data"),
		},
	}

	// Verify ChunkData interface satisfaction
	var cd flowziochunk.ChunkData = chunk
	require.Equal(t, []byte("promoted-chunk-data"), cd.ChunkData())

	// Verify flowziochunk.GetData helper
	data, err := flowziochunk.GetData(chunk)
	require.NoError(t, err)
	require.Equal(t, []byte("promoted-chunk-data"), data)

	// Verify flowziochunk.MustGetData helper
	require.Equal(t, []byte("promoted-chunk-data"), flowziochunk.MustGetData(chunk))
}

