package flowzfetch_test

import . "github.com/infinity6-ai/gox/flowz/flowzfetch"

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitDiscard(t *testing.T) {
	ctx := context.Background()

	t.Run("discards_elements_successfully", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2, 3, 4, 5}, true)
		n, err := Discard(ctx, split.Read, 3)
		require.NoError(t, err)
		require.Equal(t, 3, n)

		// Remaining elements should be 4, 5
		buf := make([]int, 2)
		rn, rErr := split.Read(ctx, buf, len(buf))
		require.NoError(t, rErr)
		require.Equal(t, 2, rn)
		require.Equal(t, []int{4, 5}, buf)
	})

	t.Run("zero_or_negative_max_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2}, true)
		n, err := Discard(ctx, split.Read, 0)
		require.NoError(t, err)
		require.Equal(t, 0, n)

		n, err = Discard(ctx, split.Read, -5)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		_, err := Discard[int](ctx, nil, 5)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitDiscardFully(t *testing.T) {
	ctx := context.Background()

	t.Run("single_call_exact_discard", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2, 3, 4, 5}, true)
		n, err := DiscardFully(ctx, split.Read, 3)
		require.NoError(t, err)
		require.Equal(t, 3, n)
	})

	t.Run("single_call_partial_returns_partial_handled_error", func(t *testing.T) {
		// Only 2 items available, but 5 requested
		split := flowz.NewSliceSplit([]int{1, 2}, true)
		n, err := DiscardFully(ctx, split.Read, 5)
		require.Error(t, err)
		require.Equal(t, 2, n)

		var perr *flowz.PartialHandledError
		require.True(t, errors.As(err, &perr))
		require.Equal(t, 2, perr.HandledCount)
		require.ErrorIs(t, perr.Err, io.EOF)
	})

	t.Run("single_call_zero_max_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2}, true)
		n, err := DiscardFully(ctx, split.Read, 0)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		_, err := DiscardFully[int](ctx, nil, 3)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitDiscardUntilFully(t *testing.T) {
	ctx := context.Background()

	t.Run("loops_until_full_discard_achieved", func(t *testing.T) {
		// Mock fetcher that only discards 2 items per call
		itemsRemaining := 7
		fetch := func(ctx context.Context, out []int, max int) (int, error) {
			if itemsRemaining <= 0 {
				return 0, io.EOF
			}
			chunk := min(max, min(2, itemsRemaining))
			itemsRemaining -= chunk
			return chunk, nil
		}

		n, err := DiscardUntilFully(ctx, fetch, 6)
		require.NoError(t, err)
		require.Equal(t, 6, n)
		require.Equal(t, 1, itemsRemaining)
	})

	t.Run("returns_partial_error_if_source_exhausted_before_max", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2, 3}, true)
		n, err := DiscardUntilFully(ctx, split.Read, 5)
		require.Error(t, err)
		require.Equal(t, 3, n)

		var perr *flowz.PartialHandledError
		require.True(t, errors.As(err, &perr))
		require.Equal(t, 3, perr.HandledCount)
		require.ErrorIs(t, perr.Err, io.EOF)
	})

	t.Run("zero_max_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1, 2}, true)
		n, err := DiscardUntilFully(ctx, split.Read, 0)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		_, err := DiscardUntilFully[int](ctx, nil, 3)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitReadMax(t *testing.T) {
	ctx := context.Background()

	t.Run("reads_up_to_len_out", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{10, 20, 30}, true)
		buf := make([]int, 2)
		n, err := ReadMax(ctx, split.Read, buf)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{10, 20}, buf)
	})

	t.Run("empty_out_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{10}, true)
		n, err := ReadMax(ctx, split.Read, nil)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		buf := make([]int, 2)
		_, err := ReadMax(ctx, nil, buf)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitReadFully(t *testing.T) {
	type testScenario struct {
		name          string
		items         []int
		bufferLen     int
		expectedCount int
		expectPartial bool
		expectedCause error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		split := flowz.NewSliceSplit(s.items, true)
		buf := make([]int, s.bufferLen)

		n, err := ReadFully(ctx, split.Read, buf)
		require.Equal(t, s.expectedCount, n)

		if s.expectPartial {
			require.Error(t, err)
			var perr *flowz.PartialHandledError
			require.True(t, errors.As(err, &perr))
			require.Equal(t, s.expectedCount, perr.HandledCount)
			if s.expectedCause != nil {
				require.ErrorIs(t, perr.Err, s.expectedCause)
			}
		} else {
			require.NoError(t, err)
			require.Equal(t, s.items[:s.expectedCount], buf[:s.expectedCount])
		}
	}

	t.Run("exact_read_fully_in_single_call", func(t *testing.T) {
		check(t, testScenario{
			name:          "single call exact fill",
			items:         []int{1, 2, 3, 4, 5},
			bufferLen:     3,
			expectedCount: 3,
			expectPartial: false,
		})
	})

	t.Run("partial_read_returns_partial_handled_error_on_eof", func(t *testing.T) {
		// Fetcher that returns partial count with io.EOF
		fetch := func(ctx context.Context, out []int, max int) (int, error) {
			copy(out[:2], []int{1, 2})
			return 2, io.EOF
		}
		buf := make([]int, 5)
		n, err := ReadFully(context.Background(), fetch, buf)
		require.Equal(t, 2, n)
		require.Error(t, err)

		var perr *flowz.PartialHandledError
		require.True(t, errors.As(err, &perr))
		require.Equal(t, 2, perr.HandledCount)
		require.ErrorIs(t, perr.Err, io.EOF)
	})

	t.Run("empty_out_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1}, true)
		n, err := ReadFully(context.Background(), split.Read, nil)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("partial_read_without_eof_returns_unexpected_eof", func(t *testing.T) {
		// Mock fetcher that returns partial count with nil error
		fetch := func(ctx context.Context, out []int, max int) (int, error) {
			copy(out[:2], []int{10, 20})
			return 2, nil
		}
		buf := make([]int, 5)
		n, err := ReadFully(context.Background(), fetch, buf)
		require.Equal(t, 2, n)
		require.Error(t, err)

		var perr *flowz.PartialHandledError
		require.True(t, errors.As(err, &perr))
		require.Equal(t, 2, perr.HandledCount)
		require.ErrorIs(t, perr.Err, io.ErrUnexpectedEOF)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		buf := make([]int, 3)
		_, err := ReadFully(context.Background(), nil, buf)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitReadUntilFully(t *testing.T) {
	type testScenario struct {
		name          string
		chunkSize     int
		totalItems    int
		bufferLen     int
		expectedCount int
		expectPartial bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.totalItems)
		for i := range items {
			items[i] = (i + 1) * 10
		}

		cursor := 0
		fetch := func(ctx context.Context, out []int, max int) (int, error) {
			if cursor >= len(items) {
				return 0, io.EOF
			}
			toRead := min(max, min(s.chunkSize, len(items)-cursor))
			copy(out[:toRead], items[cursor:cursor+toRead])
			cursor += toRead
			return toRead, nil
		}

		buf := make([]int, s.bufferLen)
		n, err := ReadUntilFully(ctx, fetch, buf)
		require.Equal(t, s.expectedCount, n)

		if s.expectPartial {
			require.Error(t, err)
			var perr *flowz.PartialHandledError
			require.True(t, errors.As(err, &perr))
			require.Equal(t, s.expectedCount, perr.HandledCount)
		} else {
			require.NoError(t, err)
			require.Equal(t, items[:s.expectedCount], buf[:s.expectedCount])
		}
	}

	t.Run("fills_buffer_across_multiple_iterations", func(t *testing.T) {
		check(t, testScenario{
			name:          "2-item chunks filling 5-item buffer",
			chunkSize:     2,
			totalItems:    10,
			bufferLen:     5,
			expectedCount: 5,
			expectPartial: false,
		})
	})

	t.Run("exhausts_before_filling_buffer_returns_partial_error", func(t *testing.T) {
		check(t, testScenario{
			name:          "source runs out after 3 items for 5-item buffer",
			chunkSize:     2,
			totalItems:    3,
			bufferLen:     5,
			expectedCount: 3,
			expectPartial: true,
		})
	})

	t.Run("empty_out_returns_zero", func(t *testing.T) {
		split := flowz.NewSliceSplit([]int{1}, true)
		n, err := ReadUntilFully(context.Background(), split.Read, nil)
		require.NoError(t, err)
		require.Equal(t, 0, n)
	})

	t.Run("nil_fetch_returns_error", func(t *testing.T) {
		buf := make([]int, 3)
		_, err := ReadUntilFully(context.Background(), nil, buf)
		require.Error(t, err)
		require.Contains(t, err.Error(), "fetch function cannot be nil")
	})
}

func TestUnitParsePartialHandledCount(t *testing.T) {
	type testScenario struct {
		name          string
		inputErr      error
		inputN        int
		expectedCount int
		expectedErr   error
	}

	customErr := fmt.Errorf("underlying network stall")

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		count, err := ParsePartialHandledCount(s.inputErr, s.inputN)
		require.Equal(t, s.expectedCount, count)
		if s.expectedErr != nil {
			require.ErrorIs(t, err, s.expectedErr)
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("nil_error_returns_n_and_nil", func(t *testing.T) {
		check(t, testScenario{
			name:          "successful read of 5 items",
			inputErr:      nil,
			inputN:        5,
			expectedCount: 5,
			expectedErr:   nil,
		})
	})

	t.Run("partial_handled_error_extracts_count_and_cause", func(t *testing.T) {
		perr := &flowz.PartialHandledError{
			HandledCount: 3,
			Err:          customErr,
		}
		check(t, testScenario{
			name:          "partial read of 3 items before failure",
			inputErr:      perr,
			inputN:        0,
			expectedCount: 3,
			expectedErr:   customErr,
		})
	})

	t.Run("regular_error_returns_input_n_and_error", func(t *testing.T) {
		check(t, testScenario{
			name:          "regular error without PartialHandledError wrapper",
			inputErr:      customErr,
			inputN:        2,
			expectedCount: 2,
			expectedErr:   customErr,
		})
	})
}
