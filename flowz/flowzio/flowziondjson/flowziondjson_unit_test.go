package flowziondjson_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziondjson"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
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

		// 3. Decode from buffer into sink
		decoded := []userRecord{}
		sink := func(ctx context.Context, values ...userRecord) error {
			decoded = append(decoded, values...)
			return nil
		}

		decoder := flowziondjson.Decoder[userRecord]()
		err = decoder(ctx, &buf, sink)
		require.NoError(t, err)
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

func TestUnitNDJSONEarlyStop(t *testing.T) {
	type testScenario struct {
		name      string
		total     int
		stopAfter int
	}

	check := func(t *testing.T, s testScenario) {
		ctx := context.Background()

		// Encode N items into buffer
		var buf bytes.Buffer
		for i := 1; i <= s.total; i++ {
			buf.WriteString(`{"id":` + string(rune('0'+i)) + `,"name":"user"}` + "\n")
		}

		// Sink stops after stopAfter items
		var received []userRecord
		written := 0
		sink := func(ctx context.Context, values ...userRecord) error {
			for _, v := range values {
				received = append(received, v)
				written++
				if written >= s.stopAfter {
					return &flowziospec.ErrStop{Written: optionalz.Present(written)}
				}
			}
			return nil
		}

		decoder := flowziondjson.Decoder[userRecord]()
		err := decoder(ctx, &buf, sink)

		var stopErr *flowziospec.ErrStop
		require.Error(t, err)
		require.True(t, errors.As(err, &stopErr))
		require.NotNil(t, stopErr.Written)
		require.Equal(t, s.stopAfter, stopErr.Written.Must())
		require.Equal(t, s.stopAfter, len(received))
	}

	t.Run("stop_at_second_item", func(t *testing.T) {
		check(t, testScenario{
			name:      "stop early at 2 items out of 5",
			total:     5,
			stopAfter: 2,
		})
	})
}
