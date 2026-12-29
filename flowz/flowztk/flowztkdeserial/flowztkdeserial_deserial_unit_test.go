package flowztkdeserial_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziondjson"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"

	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkdeserial"
)

type sampleUser struct {
	ID   int    `json:"id" csv:"id"`
	Name string `json:"name" csv:"name"`
}

func makeChunk(u *urlz.Url, data []byte, isLast bool) flowztkfszreadchunk.Chunk {
	return flowztkfszreadchunk.Chunk{
		Url: u,
		Chunk: flowziochunk.Chunk{
			Data:   data,
			IsLast: isLast,
		},
	}
}

func TestUnitDeserialBasic(t *testing.T) {
	type testScenario struct {
		name     string
		chunks   []flowztkfszreadchunk.Chunk
		opts     Options[sampleUser]
		expected []sampleUser
		err      error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		in := sliceflowz.NewPipe(s.chunks, 100)
		p := New(in, s.opts)

		results, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
		if s.err != nil {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.err.Error())
		} else {
			require.NoError(t, err)
			require.Equal(t, s.expected, results)
		}
	}

	t.Run("decodes_single_ndjson_chunk", func(t *testing.T) {
		data := `{"id": 1, "name": "Alice"}
{"id": 2, "name": "Bob"}`
		check(t, testScenario{
			name: "decodes single ndjson chunk",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(data), true),
			},
			expected: []sampleUser{
				{ID: 1, Name: "Alice"},
				{ID: 2, Name: "Bob"},
			},
		})
	})

	t.Run("decodes_fragmented_ndjson_chunks", func(t *testing.T) {
		check(t, testScenario{
			name: "decodes fragmented ndjson chunks",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(`{"id": 1, "na`), false),
				makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(`me": "Alice"}`+"\n"+`{"id": 2, "name": `), false),
				makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(`"Bob"}`), true),
			},
			expected: []sampleUser{
				{ID: 1, Name: "Alice"},
				{ID: 2, Name: "Bob"},
			},
		})
	})

	t.Run("decodes_csv_with_headers", func(t *testing.T) {
		data := `id,name
10,Charlie
20,Dave`
		check(t, testScenario{
			name: "decodes csv with headers",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///users.csv"), []byte(data), true),
			},
			expected: []sampleUser{
				{ID: 10, Name: "Charlie"},
				{ID: 20, Name: "Dave"},
			},
		})
	})

	t.Run("decodes_multiple_files_seamlessly", func(t *testing.T) {
		check(t, testScenario{
			name: "decodes multiple files seamlessly",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///1.ndjson"), []byte(`{"id": 1, "name": "A"}`), true),
				makeChunk(urlz.MustParse("file:///2.csv"), []byte("id,name\n2,B"), true),
			},
			expected: []sampleUser{
				{ID: 1, Name: "A"},
				{ID: 2, Name: "B"},
			},
		})
	})

	t.Run("handles_gzip_compression_via_byext", func(t *testing.T) {
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		_, err := gw.Write([]byte(`{"id": 42, "name": "Gzip"}`))
		require.NoError(t, err)
		require.NoError(t, gw.Close())

		check(t, testScenario{
			name: "handles gzip compression via byext",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///data.ndjson.gz"), buf.Bytes(), true),
			},
			expected: []sampleUser{
				{ID: 42, Name: "Gzip"},
			},
		})
	})

	t.Run("handles_empty_file", func(t *testing.T) {
		check(t, testScenario{
			name: "handles empty file",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///empty.ndjson"), []byte(""), true),
				makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(`{"id": 1, "name": "Alice"}`), true),
			},
			expected: []sampleUser{
				{ID: 1, Name: "Alice"},
			},
		})
	})

	t.Run("handles_custom_resolver", func(t *testing.T) {
		check(t, testScenario{
			name: "handles custom resolver",
			opts: Options[sampleUser]{
				Resolver: func(ctx context.Context, u *urlz.Url) (*flowzio.Deserializer[sampleUser], error) {
					return flowzio.NewDeserial(flowziondjson.Decoder[sampleUser]()), nil
				},
			},
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(nil, []byte(`{"id": 99, "name": "Unknown"}`), true),
			},
			expected: []sampleUser{
				{ID: 99, Name: "Unknown"},
			},
		})
	})

	t.Run("propagates_error_on_invalid_format", func(t *testing.T) {
		check(t, testScenario{
			name: "propagates error on invalid format",
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///bad.ndjson"), []byte(`{"id": "not_an_int"}`), true),
			},
			err: errors.New("deserial file:///bad.ndjson"),
		})
	})

	t.Run("suppresses_error_with_onerror", func(t *testing.T) {
		check(t, testScenario{
			name: "suppresses error with onerror",
			opts: Options[sampleUser]{
				OnError: func(u *urlz.Url, err error) error {
					return nil // Suppress all errors
				},
			},
			chunks: []flowztkfszreadchunk.Chunk{
				makeChunk(urlz.MustParse("file:///bad.ndjson"), []byte(`{"id": "not_an_int"}`), true),
				makeChunk(urlz.MustParse("file:///good.ndjson"), []byte(`{"id": 100, "name": "Good"}`), true),
			},
			expected: []sampleUser{
				{ID: 100, Name: "Good"},
			},
		})
	})
}

func TestUnitDeserialPeekAndRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	chunks := []flowztkfszreadchunk.Chunk{
		makeChunk(urlz.MustParse("file:///users.ndjson"), []byte(`{"id": 1, "name": "A"}`+"\n"+`{"id": 2, "name": "B"}`), true),
	}
	in := sliceflowz.NewPipe(chunks, 1)
	p := New(in, Options[sampleUser]{})

	var splits [1]flowz.Split[sampleUser]
	n, err := p.ReadSplits(ctx, splits[:])
	require.NoError(t, err)
	require.Equal(t, 1, n)

	sp := splits[0]
	defer sp.Close()

	// Peek first element
	peekBuf := make([]sampleUser, 1)
	pn, err := sp.Peek(ctx, peekBuf)
	require.NoError(t, err)
	require.Equal(t, 1, pn)
	require.Equal(t, sampleUser{ID: 1, Name: "A"}, peekBuf[0])

	// Read both elements
	readBuf := make([]sampleUser, 2)
	rn, err := sp.Read(ctx, readBuf, 2)
	if err != io.EOF {
		require.NoError(t, err)
	}
	require.Equal(t, 2, rn)
	require.Equal(t, sampleUser{ID: 1, Name: "A"}, readBuf[0])
	require.Equal(t, sampleUser{ID: 2, Name: "B"}, readBuf[1])
}

func TestUnitDeserialTextLines(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, err := gw.Write([]byte("line 1: start\nline 2: middle\nline 3: end"))
	require.NoError(t, err)
	require.NoError(t, gw.Close())

	chunks := []flowztkfszreadchunk.Chunk{
		makeChunk(urlz.MustParse("file:///app.log.gz"), buf.Bytes(), true),
	}
	in := sliceflowz.NewPipe(chunks, 1)
	p := New[string](in, Options[string]{})

	results, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)
	require.Equal(t, []string{"line 1: start", "line 2: middle", "line 3: end"}, results)
}
