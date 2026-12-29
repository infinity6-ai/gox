package flowziondjson_test

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziondjson"
	"github.com/stretchr/testify/require"
)

type userRecord struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func TestUnitNDJSONRoundTrip(t *testing.T) {
	type testScenario struct {
		name  string
		items []userRecord
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		// 1. Source emitting items
		cursor := 0
		source := func(ctx context.Context, values []userRecord) (int, error) {
			if cursor >= len(s.items) {
				return 0, io.EOF
			}
			n := copy(values, s.items[cursor:])
			cursor += n
			if cursor >= len(s.items) {
				return n, io.EOF
			}
			return n, nil
		}

		// 2. Encode to buffer
		var buf bytes.Buffer
		encoder := flowziondjson.Encoder[userRecord]()
		err := encoder(ctx, source, &buf)
		require.NoError(t, err)

		// 3. Decode from buffer via pull StreamDecoder
		decoder := flowziondjson.Decoder[userRecord]()
		stream, err := decoder(&buf)
		require.NoError(t, err)
		defer stream.Close()

		decoded := []userRecord{}
		readBuf := make([]userRecord, 2)
		for {
			n, rErr := stream.Read(ctx, readBuf)
			if n > 0 {
				decoded = append(decoded, readBuf[:n]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}
		require.Equal(t, s.items, decoded)
	}

	t.Run("multiple_records", func(t *testing.T) {
		check(t, testScenario{
			name: "encode and decode 3 users",
			items: []userRecord{
				{ID: 1, Name: "Alice"},
				{ID: 2, Name: "Bob"},
				{ID: 3, Name: "Charlie"},
			},
		})
	})

	t.Run("empty_stream", func(t *testing.T) {
		check(t, testScenario{
			name:  "empty list of users",
			items: []userRecord{},
		})
	})
}

func TestUnitNDJSONPartialRead(t *testing.T) {
	type testScenario struct {
		name      string
		total     int
		readCount int
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		// Encode N items into buffer
		var buf bytes.Buffer
		for i := 1; i <= s.total; i++ {
			buf.WriteString(`{"id":` + string(rune('0'+i)) + `,"name":"user"}` + "\n")
		}

		decoder := flowziondjson.Decoder[userRecord]()
		stream, err := decoder(&buf)
		require.NoError(t, err)

		// Read only readCount items then close
		received := make([]userRecord, s.readCount)
		n, err := stream.Read(ctx, received)
		require.NoError(t, err)
		require.Equal(t, s.readCount, n)
		require.NoError(t, stream.Close())
	}

	t.Run("read_partial_items", func(t *testing.T) {
		check(t, testScenario{
			name:      "read only 2 items out of 5",
			total:     5,
			readCount: 2,
		})
	})
}
