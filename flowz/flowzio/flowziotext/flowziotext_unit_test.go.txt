package flowziotext_test

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziotext"
	"github.com/stretchr/testify/require"
)

func TestUnitTextRoundTrip(t *testing.T) {
	type testScenario struct {
		name  string
		lines []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// 1. Source emitting lines
		cursor := 0
		source := func(ctx context.Context, values []string) (int, error) {
			if cursor >= len(s.lines) {
				return 0, io.EOF
			}
			n := copy(values, s.lines[cursor:])
			cursor += n
			if cursor >= len(s.lines) {
				return n, io.EOF
			}
			return n, nil
		}

		// 2. Encode to buffer
		var buf bytes.Buffer
		encoder := flowziotext.Encoder[string]()
		err := encoder(ctx, source, &buf)
		require.NoError(t, err)

		// 3. Decode from buffer via pull StreamDecoder
		decoder := flowziotext.Decoder[string]()
		stream, err := decoder(&buf)
		require.NoError(t, err)
		defer stream.Close()

		var decoded []string
		readBuf := make([]string, 2)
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
		require.Equal(t, s.lines, decoded)
	}

	t.Run("multiple_lines", func(t *testing.T) {
		check(t, testScenario{
			name: "encode and decode 3 lines",
			lines: []string{
				"line 1: hello",
				"line 2: world",
				"line 3: flowz",
			},
		})
	})

	t.Run("empty_stream", func(t *testing.T) {
		check(t, testScenario{
			name:  "empty list of lines",
			lines: nil,
		})
	})
}
