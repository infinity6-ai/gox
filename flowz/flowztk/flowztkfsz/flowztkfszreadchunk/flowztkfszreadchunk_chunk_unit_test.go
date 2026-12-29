package flowztkfszreadchunk_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

func mockReader(ctx context.Context, u *urlz.Url) (io.ReadCloser, error) {
	if u == nil {
		return nil, errors.New("nil url")
	}
	content := strings.TrimPrefix(u.Path.String(), "/") // Use path as mock content
	if content == "error" {
		return nil, errors.New("mock open error")
	}
	return io.NopCloser(strings.NewReader(content)), nil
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

	p := flowztkfszreadchunk.Chunks(in, opts)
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

	p := flowztkfszreadchunk.Chunks(in, opts)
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

	p := flowztkfszreadchunk.Chunks(in, opts)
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

	p := flowztkfszreadchunk.Chunks(in, opts)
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

	p := flowztkfszreadchunk.Chunks(in, opts)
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

	p := flowztkfszreadchunk.Bytes(in, opts)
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

	p := flowztkfszreadchunk.ChunksFromStat(in, opts)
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

	p := flowztkfszreadchunk.Chunks(in, opts)
	chunks, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)

	require.Len(t, chunks, 1)
	require.Equal(t, []byte("a"), chunks[0].Data)
}
