package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitMemoryFetcher(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []int{10, 20, 30, 40, 50}
		cursor := 0

		fetcher := NewMemoryFetcher(func(ctx context.Context, out []int, max int) (int, error) {
			if out != nil && max > len(out) {
				panic("flowz: max cannot be greater than len(out)")
			}
			if max <= 0 {
				return 0, nil
			}
			if cursor >= len(items) {
				return 0, io.EOF
			}
			count := min(max, len(items)-cursor)
			if out != nil {
				copy(out[:count], items[cursor:cursor+count])
			}
			cursor += count
			if cursor >= len(items) {
				return count, io.EOF
			}
			return count, nil
		})

		// Read first batch of 2
		buf := make([]int, 2)
		n, err := fetcher.Read(ctx, buf, len(buf))
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{10, 20}, buf[:n])

		// Read second batch of 3
		buf3 := make([]int, 3)
		n, err = fetcher.Read(ctx, buf3, len(buf3))
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{30, 40, 50}, buf3[:n])

		// Next read returns EOF
		n, err = fetcher.Read(ctx, buf, len(buf))
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)
	}

	t.Run("read_and_drain_via_constructor", func(t *testing.T) {
		check(t, testScenario{
			name: "MemoryFetcher read and drain",
		})
	})
}

func TestUnitMemoryFetcherZeroValue(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []string{"alpha", "bravo", "charlie"}
		cursor := 0

		// Zero-value struct initialization with direct FetchFn assignment
		var fetcher MemoryFetcher[string]
		fetcher.FetchFn = func(ctx context.Context, out []string, max int) (int, error) {
			if out != nil && max > len(out) {
				panic("flowz: max cannot be greater than len(out)")
			}
			if max <= 0 {
				return 0, nil
			}
			if cursor >= len(items) {
				return 0, io.EOF
			}
			count := min(max, len(items)-cursor)
			if out != nil {
				copy(out[:count], items[cursor:cursor+count])
			}
			cursor += count
			if cursor >= len(items) {
				return count, io.EOF
			}
			return count, nil
		}

		dst := make([]string, 2)
		n, err := fetcher.Peek(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []string{"alpha", "bravo"}, dst[:n])

		d, dErr := fetcher.Read(ctx, nil, 1)
		require.NoError(t, dErr)
		require.Equal(t, 1, d)

		n, err = fetcher.Read(ctx, dst, len(dst))
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []string{"bravo", "charlie"}, dst[:n])
	}

	t.Run("zero_value_declaration_and_lifecycle", func(t *testing.T) {
		check(t, testScenario{
			name: "Zero value MemoryFetcher",
		})
	})
}

func TestUnitMemoryFetcherPeekDiscard(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []int{1, 2, 3, 4, 5, 6, 7}
		cursor := 0

		var fetcher MemoryFetcher[int]
		fetcher.FetchFn = func(ctx context.Context, out []int, max int) (int, error) {
			if out != nil && max > len(out) {
				panic("flowz: max cannot be greater than len(out)")
			}
			if max <= 0 {
				return 0, nil
			}
			if cursor >= len(items) {
				return 0, io.EOF
			}
			count := min(max, len(items)-cursor)
			if out != nil {
				copy(out[:count], items[cursor:cursor+count])
			}
			cursor += count
			return count, nil
		}

		// Peek 3 items: should not advance cursor
		buf := make([]int, 3)
		n, err := fetcher.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{1, 2, 3}, buf[:n])

		// Peek again, same data
		n2, err2 := fetcher.Peek(ctx, buf)
		require.NoError(t, err2)
		require.Equal(t, 3, n2)
		require.Equal(t, []int{1, 2, 3}, buf[:n2])

		// Discard 2 items via Read with nil out
		discarded, dErr := fetcher.Read(ctx, nil, 2)
		require.NoError(t, dErr)
		require.Equal(t, 2, discarded)

		// Next Peek shows 3, 4, 5
		n, err = fetcher.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{3, 4, 5}, buf[:n])

		// Discard remaining 1 item from buffer
		discarded, dErr = fetcher.Read(ctx, nil, 1)
		require.NoError(t, dErr)
		require.Equal(t, 1, discarded)

		// Peek next 3 items: 4, 5, 6
		n, err = fetcher.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{4, 5, 6}, buf[:n])

		// Discard 4 items (3 from buffer + 1 via out == nil upstream discard!)
		discarded, dErr = fetcher.Read(ctx, nil, 4)
		require.NoError(t, dErr)
		require.Equal(t, 4, discarded)

		// Now stream should be empty
		n, err = fetcher.Read(ctx, buf, len(buf))
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)
	}

	t.Run("two_phase_peek_discard_sequence", func(t *testing.T) {
		check(t, testScenario{
			name: "Peek and Discard sequence",
		})
	})
}

func TestUnitMemoryFetcherByteSize(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := []string{"hello", "world", "stream"}
		cursor := 0

		var fetcher MemoryFetcher[string]
		fetcher.FetchFn = func(ctx context.Context, out []string, max int) (int, error) {
			if out != nil && max > len(out) {
				panic("flowz: max cannot be greater than len(out)")
			}
			if max <= 0 {
				return 0, nil
			}
			if cursor >= len(items) {
				return 0, io.EOF
			}
			count := min(max, len(items)-cursor)
			if out != nil {
				copy(out[:count], items[cursor:cursor+count])
			}
			cursor += count
			return count, nil
		}

		require.Equal(t, 0, fetcher.ByteSize())

		dst := make([]string, 2)
		n, err := fetcher.Peek(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []string{"hello", "world"}, dst[:n])

		// ByteSize must be > 0 while items are buffered
		require.True(t, fetcher.ByteSize() > 0)

		// Discard 1 item: ByteSize should decrease
		prevSize := fetcher.ByteSize()
		d, dErr := fetcher.Read(ctx, nil, 1)
		require.NoError(t, dErr)
		require.Equal(t, 1, d)
		require.True(t, fetcher.ByteSize() < prevSize)

		// Discard second item: ByteSize drops to 0
		d, dErr = fetcher.Read(ctx, nil, 1)
		require.NoError(t, dErr)
		require.Equal(t, 1, d)
		require.Equal(t, 0, fetcher.ByteSize())
	}

	t.Run("bytesize_tracking", func(t *testing.T) {
		check(t, testScenario{
			name: "Byte size tracking",
		})
	})
}

func TestUnitMemoryFetcherNilFetchFnPanic(t *testing.T) {
	ctx := context.Background()
	var fetcher MemoryFetcher[int]
	buf := make([]int, 2)

	require.PanicsWithValue(t, "flowz: MemoryFetcher FetchFn cannot be nil", func() {
		_, _ = fetcher.Peek(ctx, buf)
	})

	require.PanicsWithValue(t, "flowz: MemoryFetcher FetchFn cannot be nil", func() {
		_, _ = fetcher.Read(ctx, buf, len(buf))
	})

	require.PanicsWithValue(t, "flowz: MemoryFetcher FetchFn cannot be nil", func() {
		_, _ = fetcher.Read(ctx, nil, 1)
	})
}

func TestUnitMemoryFetcherReadMaxExceedsLenPanic(t *testing.T) {
	ctx := context.Background()
	fetcher := NewMemoryFetcher(func(ctx context.Context, out []int, max int) (int, error) {
		return 0, nil
	})
	buf := make([]int, 2)

	require.PanicsWithValue(t, "flowz: MemoryFetcher Read max exceeds out slice length", func() {
		_, _ = fetcher.Read(ctx, buf, 5)
	})
}
