package flowz

import (
	"context"
	"fmt"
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

		var fetcher *MemoryFetcher[int]
		fetcher = NewMemoryFetcher[int](func(ctx context.Context, targetCount int) error {
			for fetcher.Buffered() < targetCount && cursor < len(items) {
				fetcher.Append(items[cursor])
				cursor++
			}
			if cursor >= len(items) {
				fetcher.SetEOF()
			}
			return nil
		})

		// Read first batch of 2
		buf := make([]int, 2)
		n, err := fetcher.Read(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{10, 20}, buf[:n])

		// Read second batch of 3
		buf3 := make([]int, 3)
		n, err = fetcher.Read(ctx, buf3)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{30, 40, 50}, buf3[:n])

		// Next read returns EOF
		n, err = fetcher.Read(ctx, buf)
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
		fetcher.FetchFn = func(ctx context.Context, targetCount int) error {
			for fetcher.Buffered() < targetCount && cursor < len(items) {
				fetcher.Append(items[cursor])
				cursor++
			}
			if cursor >= len(items) {
				fetcher.SetEOF()
			}
			return nil
		}

		dst := make([]string, 2)
		n, err := fetcher.Peek(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []string{"alpha", "bravo"}, dst[:n])

		d, dErr := fetcher.Discard(1)
		require.NoError(t, dErr)
		require.Equal(t, 1, d)

		n, err = fetcher.Read(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []string{"bravo", "charlie"}, dst[:n])

		fetcher.Reset()
		require.Equal(t, 0, fetcher.Buffered())
		require.Equal(t, 0, fetcher.ByteSize())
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
		fetcher.FetchFn = func(ctx context.Context, targetCount int) error {
			for fetcher.Buffered() < targetCount && cursor < len(items) {
				fetcher.Append(items[cursor])
				cursor++
			}
			if cursor >= len(items) {
				fetcher.SetEOF()
			}
			return nil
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

		// Discard 2 items
		discarded, dErr := fetcher.Discard(2)
		require.NoError(t, dErr)
		require.Equal(t, 2, discarded)

		// Next Peek shows 3, 4, 5
		n, err = fetcher.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []int{3, 4, 5}, buf[:n])

		// Discard remaining 3 items
		discarded, dErr = fetcher.Discard(3)
		require.NoError(t, dErr)
		require.Equal(t, 3, discarded)

		// Peek next 2 items
		n, err = fetcher.Peek(ctx, buf)
		require.NoError(t, err)
		require.Equal(t, 2, n)
		require.Equal(t, []int{6, 7}, buf[:n])

		// Discard remaining 2 items
		discarded, dErr = fetcher.Discard(2)
		require.NoError(t, dErr)
		require.Equal(t, 2, discarded)

		// Now stream should be empty
		n, err = fetcher.Read(ctx, buf)
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)
	}

	t.Run("two_phase_peek_discard_sequence", func(t *testing.T) {
		check(t, testScenario{
			name: "Peek and Discard sequence",
		})
	})
}

func TestUnitMemoryFetcherCustomFetchAndByteSize(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var fetcher MemoryFetcher[string]
		produced := 0

		fetcher.FetchFn = func(ctx context.Context, targetCount int) error {
			for fetcher.Buffered() < targetCount && produced < 5 {
				produced++
				fetcher.Append(fmt.Sprintf("item-%d", produced))
			}
			if produced >= 5 {
				fetcher.SetEOF()
			}
			return nil
		}

		require.Equal(t, 0, fetcher.ByteSize())

		dst := make([]string, 3)
		n, err := fetcher.Peek(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 3, n)
		require.Equal(t, []string{"item-1", "item-2", "item-3"}, dst[:n])

		// ByteSize must be > 0 while items are buffered
		require.True(t, fetcher.ByteSize() > 0)
		require.Equal(t, 3, fetcher.Buffered())

		// Discard 2 items: ByteSize should decrease
		prevSize := fetcher.ByteSize()
		d, dErr := fetcher.Discard(2)
		require.NoError(t, dErr)
		require.Equal(t, 2, d)
		require.Equal(t, 1, fetcher.Buffered())
		require.True(t, fetcher.ByteSize() < prevSize)
	}

	t.Run("custom_fetch_and_bytesize_tracking", func(t *testing.T) {
		check(t, testScenario{
			name: "Custom fetch and byte size",
		})
	})
}
