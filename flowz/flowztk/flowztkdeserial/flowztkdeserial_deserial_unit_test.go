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
				{
					Url:    urlz.MustParse("file:///users.ndjson"),
					Data:   []byte(data),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///users.ndjson"),
					Data:   []byte(`{"id": 1, "na`),
					IsLast: false,
				},
				{
					Url:    urlz.MustParse("file:///users.ndjson"),
					Data:   []byte(`me": "Alice"}` + "\n" + `{"id": 2, "name": `),
					IsLast: false,
				},
				{
					Url:    urlz.MustParse("file:///users.ndjson"),
					Data:   []byte(`"Bob"}`),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///users.csv"),
					Data:   []byte(data),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///1.ndjson"),
					Data:   []byte(`{"id": 1, "name": "A"}`),
					IsLast: true,
				},
				{
					Url:    urlz.MustParse("file:///2.csv"),
					Data:   []byte("id,name\n2,B"),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///data.ndjson.gz"),
					Data:   buf.Bytes(),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///empty.ndjson"),
					Data:   []byte(""),
					IsLast: true,
				},
				{
					Url:    urlz.MustParse("file:///users.ndjson"),
					Data:   []byte(`{"id": 1, "name": "Alice"}`),
					IsLast: true,
				},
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
				{
					Url:    nil, // URL can be nil if resolver handles it
					Data:   []byte(`{"id": 99, "name": "Unknown"}`),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///bad.ndjson"),
					Data:   []byte(`{"id": "not_an_int"}`),
					IsLast: true,
				},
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
				{
					Url:    urlz.MustParse("file:///bad.ndjson"),
					Data:   []byte(`{"id": "not_an_int"}`),
					IsLast: true,
				},
				{
					Url:    urlz.MustParse("file:///good.ndjson"),
					Data:   []byte(`{"id": 100, "name": "Good"}`),
					IsLast: true,
				},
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
		{
			Url:    urlz.MustParse("file:///users.ndjson"),
			Data:   []byte(`{"id": 1, "name": "A"}` + "\n" + `{"id": 2, "name": "B"}`),
			IsLast: true,
		},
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
