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
