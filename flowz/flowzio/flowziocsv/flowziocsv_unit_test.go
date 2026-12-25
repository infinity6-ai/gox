package flowziocsv_test

import . "github.com/infinity6-ai/gox/flowz/flowzio/flowziocsv"

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/stretchr/testify/require"
)

type userRow struct {
	ID    int    `csv:"id"`
	Name  string `csv:"name"`
	Email string `csv:"email"`
}

func TestUnitCsvRoundTrip(t *testing.T) {
	type testScenario struct {
		name     string
		opts     Options
		items    []userRow
		expected []userRow
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// 1. Encode
		enc := Encoder[userRow](s.opts)
		var buf bytes.Buffer

		sourceIdx := 0
		src := func(ctx context.Context, dst []userRow) (int, error) {
			if sourceIdx >= len(s.items) {
				return 0, io.EOF
			}
			n := copy(dst, s.items[sourceIdx:])
			sourceIdx += n
			if sourceIdx >= len(s.items) {
				return n, io.EOF
			}
			return n, nil
		}

		err := enc(ctx, src, &buf)
		require.NoError(t, err)

		// 2. Decode
		dec := Decoder[userRow](s.opts)
		var decoded []userRow
		sink := func(ctx context.Context, values ...userRow) error {
			decoded = append(decoded, values...)
			return nil
		}

		err = dec(ctx, &buf, sink)
		require.NoError(t, err)
		require.Equal(t, s.expected, decoded)
	}

	t.Run("Standard CSV struct round trip", func(t *testing.T) {
		check(t, testScenario{
			name: "Standard CSV struct round trip",
			opts: Options{},
			items: []userRow{
				{ID: 1, Name: "Alice", Email: "alice@example.com"},
				{ID: 2, Name: "Bob", Email: "bob@example.com"},
			},
			expected: []userRow{
				{ID: 1, Name: "Alice", Email: "alice@example.com"},
				{ID: 2, Name: "Bob", Email: "bob@example.com"},
			},
		})
	})

	t.Run("TSV tab-delimited round trip", func(t *testing.T) {
		check(t, testScenario{
			name: "TSV tab-delimited round trip",
			opts: Options{Comma: optionalz.Present[rune]('\t')},
			items: []userRow{
				{ID: 10, Name: "Charlie", Email: "charlie@example.com"},
			},
			expected: []userRow{
				{ID: 10, Name: "Charlie", Email: "charlie@example.com"},
			},
		})
	})

	t.Run("Empty stream round trip", func(t *testing.T) {
		check(t, testScenario{
			name:     "Empty stream round trip",
			opts:     Options{},
			items:    []userRow{},
			expected: nil,
		})
	})
}

func TestUnitCsvErrStop(t *testing.T) {
	type testScenario struct {
		name      string
		stopAfter int
		items     []userRow
		wantCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// Encode
		enc := Encoder[userRow](Options{})
		var buf bytes.Buffer

		sourceIdx := 0
		src := func(ctx context.Context, dst []userRow) (int, error) {
			if sourceIdx >= len(s.items) {
				return 0, io.EOF
			}
			n := copy(dst, s.items[sourceIdx:])
			sourceIdx += n
			return n, nil
		}

		err := enc(ctx, src, &buf)
		require.NoError(t, err)

		// Decode with early stop
		dec := Decoder[userRow](Options{})
		var collected []userRow
		sink := func(ctx context.Context, values ...userRow) error {
			collected = append(collected, values...)
			if len(collected) >= s.stopAfter {
				written := len(collected)
				return &flowziospec.ErrStop{Written: optionalz.Present(written)}
			}
			return nil
		}

		err = dec(ctx, &buf, sink)
		require.NoError(t, err)
		require.Equal(t, s.wantCount, len(collected))
	}

	t.Run("Early stop after 1 item out of 5", func(t *testing.T) {
		check(t, testScenario{
			name:      "Early stop after 1 item out of 5",
			stopAfter: 1,
			items: []userRow{
				{ID: 1, Name: "A"},
				{ID: 2, Name: "B"},
				{ID: 3, Name: "C"},
				{ID: 4, Name: "D"},
				{ID: 5, Name: "E"},
			},
			wantCount: 1,
		})
	})
}

func TestUnitCsvContextCancellation(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // immediately cancelled

		enc := Encoder[userRow](Options{})
		var buf bytes.Buffer
		src := func(ctx context.Context, dst []userRow) (int, error) {
			return 0, io.EOF
		}

		err := enc(ctx, src, &buf)
		require.ErrorIs(t, err, context.Canceled)

		dec := Decoder[userRow](Options{})
		sink := func(ctx context.Context, values ...userRow) error {
			return nil
		}

		err = dec(ctx, bytes.NewReader([]byte("id,name,email\n1,Alice,a@b.com\n")), sink)
		require.ErrorIs(t, err, context.Canceled)
	}

	t.Run("Context cancellation halts encoder and decoder", func(t *testing.T) {
		check(t, testScenario{
			name: "Context cancellation halts encoder and decoder",
		})
	})
}

func TestUnitNewCoder(t *testing.T) {
	coder := NewCoder[userRow](Options{Comma: optionalz.Present[rune](',')})
	require.NotNil(t, coder)
	require.NotNil(t, coder.Encoder)
	require.NotNil(t, coder.Decoder)
}
