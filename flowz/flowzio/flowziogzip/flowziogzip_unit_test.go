package flowziogzip_test

import (
	"bytes"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziogzip"
	"github.com/stretchr/testify/require"
)

func TestUnitGzipDecorator(t *testing.T) {
	type testScenario struct {
		name    string
		payload []byte
	}

	check := func(t *testing.T, s testScenario) {
		var buf bytes.Buffer

		// Compress
		wDec := flowziogzip.WriterDecorator()
		wc, err := wDec(&buf)
		require.NoError(t, err)

		if len(s.payload) > 0 {
			n, writeErr := wc.Write(s.payload)
			require.NoError(t, writeErr)
			require.Equal(t, len(s.payload), n)
		}
		require.NoError(t, wc.Close())

		// Decompress
		rDec := flowziogzip.ReaderDecorator()
		r, err := rDec(&buf)
		require.NoError(t, err)

		decompressed, err := io.ReadAll(r)
		require.NoError(t, err)
		require.Equal(t, s.payload, decompressed)
	}

	t.Run("non_empty_payload", func(t *testing.T) {
		check(t, testScenario{
			name:    "hello gzip",
			payload: []byte("hello reactive data pipeline with gzip compression"),
		})
	})

	t.Run("empty_payload", func(t *testing.T) {
		check(t, testScenario{
			name:    "empty stream",
			payload: []byte{},
		})
	})
}
