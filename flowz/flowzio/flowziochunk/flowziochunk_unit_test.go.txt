package flowziochunk_test

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/stretchr/testify/require"
)

type customEnvelope struct {
	ID    string
	Chunk flowziochunk.Chunk
}

func TestUnitChunkReader(t *testing.T) {
	type testScenario struct {
		name      string
		chunks    []flowziochunk.Chunk
		splitSize int
		expected  string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		pipe := sliceflowz.NewPipe(s.chunks, s.splitSize)
		r := flowziochunk.NewReader(ctx, pipe)
		defer r.Close()

		data, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, s.expected, string(data))
	}

	t.Run("single_split_multiple_chunks", func(t *testing.T) {
		check(t, testScenario{
			name: "single split multiple chunks",
			chunks: []flowziochunk.Chunk{
				{Data: []byte("hello ")},
				{Data: []byte("world"), IsLast: true},
			},
			splitSize: 10,
			expected:  "hello world",
		})
	})

	t.Run("multi_split_sequential_drain", func(t *testing.T) {
		check(t, testScenario{
			name: "multi split sequential drain",
			chunks: []flowziochunk.Chunk{
				{Data: []byte("chunk-1\n")},
				{Data: []byte("chunk-2\n")},
				{Data: []byte("chunk-3\n"), IsLast: true},
			},
			splitSize: 1, // each split has 1 chunk
			expected:  "chunk-1\nchunk-2\nchunk-3\n",
		})
	})

	t.Run("empty_pipe", func(t *testing.T) {
		check(t, testScenario{
			name:      "empty pipe",
			chunks:    nil,
			splitSize: 1,
			expected:  "",
		})
	})
}

func TestUnitChunkReaderSmallBuffer(t *testing.T) {
	ctx := context.Background()
	chunks := []flowziochunk.Chunk{
		{Data: []byte("abcdefghijklmnopqrstuvwxyz")},
	}
	pipe := sliceflowz.NewPipe(chunks, 1)
	r := flowziochunk.NewReader(ctx, pipe)
	defer r.Close()

	buf := make([]byte, 5)
	var result []byte
	for {
		n, err := r.Read(buf)
		if n > 0 {
			result = append(result, buf[:n]...)
		}
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
	}
	require.Equal(t, "abcdefghijklmnopqrstuvwxyz", string(result))
}

func TestUnitChunkReaderFunc(t *testing.T) {
	ctx := context.Background()
	envelopes := []customEnvelope{
		{ID: "1", Chunk: flowziochunk.Chunk{Data: []byte("part1-")}},
		{ID: "2", Chunk: flowziochunk.Chunk{Data: []byte("part2"), IsLast: true}},
	}
	pipe := sliceflowz.NewPipe(envelopes, 1)
	r := flowziochunk.NewReaderFunc(ctx, pipe, func(env customEnvelope) flowziochunk.Chunk {
		return env.Chunk
	})
	defer r.Close()

	data, err := io.ReadAll(r)
	require.NoError(t, err)
	require.Equal(t, "part1-part2", string(data))
}

func TestUnitChunkReaderClosed(t *testing.T) {
	ctx := context.Background()
	pipe := sliceflowz.NewPipe([]flowziochunk.Chunk{{Data: []byte("test")}}, 1)
	r := flowziochunk.NewReader(ctx, pipe)
	require.NoError(t, r.Close())

	buf := make([]byte, 10)
	_, err := r.Read(buf)
	require.ErrorIs(t, err, io.ErrClosedPipe)
}

func TestUnitChunkGetData(t *testing.T) {
	type embeddedChunk struct {
		Name string
		flowziochunk.Chunk
	}

	type testScenario struct {
		input    any
		expected []byte
		wantErr  bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got, err := flowziochunk.GetData(s.input)
		if s.wantErr {
			require.Error(t, err)
			require.Nil(t, got)
			return
		}
		require.NoError(t, err)
		require.Equal(t, s.expected, got)
	}

	t.Run("chunk_value", func(t *testing.T) {
		check(t, testScenario{
			input:    flowziochunk.Chunk{Data: []byte("chunk-bytes")},
			expected: []byte("chunk-bytes"),
		})
	})

	t.Run("chunk_pointer", func(t *testing.T) {
		check(t, testScenario{
			input:    &flowziochunk.Chunk{Data: []byte("pointer-bytes")},
			expected: []byte("pointer-bytes"),
		})
	})

	t.Run("embedded_chunk", func(t *testing.T) {
		check(t, testScenario{
			input:    embeddedChunk{Name: "test", Chunk: flowziochunk.Chunk{Data: []byte("embedded-bytes")}},
			expected: []byte("embedded-bytes"),
		})
	})

	t.Run("raw_bytes", func(t *testing.T) {
		check(t, testScenario{
			input:    []byte("raw-bytes"),
			expected: []byte("raw-bytes"),
		})
	})

	t.Run("nil_input", func(t *testing.T) {
		check(t, testScenario{
			input:   nil,
			wantErr: true,
		})
	})

	t.Run("unsupported_type", func(t *testing.T) {
		check(t, testScenario{
			input:   12345,
			wantErr: true,
		})
	})
}

func TestUnitChunkMustGetData(t *testing.T) {
	t.Run("valid chunk returns data", func(t *testing.T) {
		data := flowziochunk.MustGetData(flowziochunk.Chunk{Data: []byte("must-data")})
		require.Equal(t, []byte("must-data"), data)
	})

	t.Run("invalid chunk panics", func(t *testing.T) {
		require.Panics(t, func() {
			flowziochunk.MustGetData(12345)
		})
	})
}
