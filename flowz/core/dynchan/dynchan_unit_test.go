package dynchan_test

import . "github.com/infinity6-ai/gox/flowz/core/dynchan"

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitDynChanFIFOAndDrain(t *testing.T) {
	type testScenario struct {
		name       string
		itemCount  int
		batchSizes []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		ch := New[int](Options{
			MinBytes: 1024,
			MaxBytes: 1024 * 1024,
		})

		// Push all items
		for i := 0; i < s.itemCount; i++ {
			err := ch.Push(ctx, i)
			require.NoError(t, err)
		}
		require.Equal(t, s.itemCount, ch.Len())
		require.True(t, ch.ByteSize() > 0)

		// Close half-closed
		err := ch.Close()
		require.NoError(t, err)
		require.True(t, ch.IsClosed())

		// Subsequent push fails
		err = ch.Push(ctx, 9999)
		require.ErrorIs(t, err, ErrClosed)

		// Pop all items and verify FIFO order
		for i := 0; i < s.itemCount; i++ {
			val, popErr := ch.Pop(ctx)
			require.NoError(t, popErr)
			require.Equal(t, i, val)
		}

		// Buffer drained, now returns io.EOF
		require.Equal(t, 0, ch.Len())
		require.Equal(t, int64(0), ch.ByteSize())
		_, popErr := ch.Pop(ctx)
		require.ErrorIs(t, popErr, io.EOF)
	}

	t.Run("fifo_ordering_and_half_closed_drain", func(t *testing.T) {
		check(t, testScenario{
			name:      "100 integers pushed then drained",
			itemCount: 100,
		})
	})
}

func TestUnitDynChanBackpressure(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// MaxBytes allows exactly two 32-byte items (64 bytes total)
		ch := New[[]byte](Options{
			MaxBytes: 64,
		})

		item1 := make([]byte, 32)
		item2 := make([]byte, 32)
		item3 := make([]byte, 32)

		require.NoError(t, ch.Push(ctx, item1))
		require.NoError(t, ch.Push(ctx, item2))
		require.True(t, ch.IsFull())

		// Pushing item3 should block because 64 + 32 > 64
		pushed := make(chan bool)
		go func() {
			err := ch.Push(ctx, item3)
			require.NoError(t, err)
			pushed <- true
		}()

		select {
		case <-pushed:
			t.Fatal("Push should have blocked on full buffer")
		case <-time.After(30 * time.Millisecond):
			// Blocked as expected
		}

		// Pop item1 to release 32 bytes
		popped, err := ch.Pop(ctx)
		require.NoError(t, err)
		require.Equal(t, item1, popped)

		// Now item3 should unblock and succeed
		select {
		case <-pushed:
			// Unblocked successfully
		case <-time.After(1 * time.Second):
			t.Fatal("Push did not unblock after Pop")
		}
	}

	t.Run("producer_blocks_on_capacity_and_unblocks_on_drain", func(t *testing.T) {
		check(t, testScenario{
			name: "Byte budget ceiling backpressure",
		})
	})
}

func TestUnitDynChanOversizedItem(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// Buffer ceiling is 100 bytes
		ch := New[[]byte](Options{
			MaxBytes: 100,
		})

		// Item is 500 bytes (exceeds maxBytes)
		oversized := make([]byte, 500)

		// Must be admitted on empty buffer to prevent deadlock
		err := ch.Push(ctx, oversized)
		require.NoError(t, err)
		require.Equal(t, 1, ch.Len())
		require.True(t, ch.IsFull())

		// Second item should block because buffer is not empty
		second := make([]byte, 10)
		secondPushed := make(chan bool)
		go func() {
			_ = ch.Push(ctx, second)
			secondPushed <- true
		}()

		select {
		case <-secondPushed:
			t.Fatal("Second item should have blocked")
		case <-time.After(30 * time.Millisecond):
			// Blocked as expected
		}

		// Pop oversized item
		got, err := ch.Pop(ctx)
		require.NoError(t, err)
		require.Equal(t, oversized, got)

		select {
		case <-secondPushed:
			// Second item unblocked
		case <-time.After(1 * time.Second):
			t.Fatal("Second item did not unblock")
		}
	}

	t.Run("admits_oversized_item_on_empty_buffer", func(t *testing.T) {
		check(t, testScenario{
			name: "Deadlock prevention on oversized payload",
		})
	})
}

func TestUnitDynChanSetLimit(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		ch := New[[]byte](Options{
			MinBytes: 50,
			MaxBytes: 100,
		})

		require.NoError(t, ch.Push(ctx, make([]byte, 100)))
		require.True(t, ch.IsFull())

		// Attempting another push will block
		pushed := make(chan bool)
		go func() {
			err := ch.Push(ctx, make([]byte, 50))
			require.NoError(t, err)
			pushed <- true
		}()

		select {
		case <-pushed:
			t.Fatal("Push should have blocked")
		case <-time.After(30 * time.Millisecond):
			// Blocked
		}

		// Dynamically expand limit from 100 to 200 bytes
		ch.SetLimit(200)
		require.Equal(t, int64(200), ch.Limit())

		// Blocked producer should unblock
		select {
		case <-pushed:
			// Unblocked successfully
		case <-time.After(1 * time.Second):
			t.Fatal("Push did not unblock after SetLimit expansion")
		}
	}

	t.Run("dynamic_limit_expansion_wakes_waiters", func(t *testing.T) {
		check(t, testScenario{
			name: "SetLimit expansion",
		})
	})
}

func TestUnitDynChanContextCancellation(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ch := New[int](Options{
			MaxBytes: 10,
		})

		// Pop on empty buffer with timeout context
		cancelCtx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()

		start := time.Now()
		_, err := ch.Pop(cancelCtx)
		duration := time.Since(start)

		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.True(t, duration >= 20*time.Millisecond)
	}

	t.Run("context_timeout_aborts_pop_wait", func(t *testing.T) {
		check(t, testScenario{
			name: "Context cancellation wakeup",
		})
	})
}

func TestUnitDynChanPopBatch(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		ch := New[int](Options{
			MaxBytes: 1024 * 1024,
		})

		for i := 0; i < 25; i++ {
			require.NoError(t, ch.Push(ctx, i))
		}

		dst := make([]int, 10)
		n, err := ch.PopBatch(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 10, n)
		for i := 0; i < 10; i++ {
			require.Equal(t, i, dst[i])
		}

		n, err = ch.PopBatch(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 10, n)
		for i := 0; i < 10; i++ {
			require.Equal(t, i+10, dst[i])
		}

		// Remaining 5 items
		n, err = ch.PopBatch(ctx, dst)
		require.NoError(t, err)
		require.Equal(t, 5, n)
		for i := 0; i < 5; i++ {
			require.Equal(t, i+20, dst[i])
		}

		require.Equal(t, 0, ch.Len())
	}

	t.Run("pop_batch_dequeues_multiple_elements", func(t *testing.T) {
		check(t, testScenario{
			name: "PopBatch draining",
		})
	})
}

func TestUnitDynChanConcurrentStress(t *testing.T) {
	type testScenario struct {
		name        string
		producers   int
		consumers   int
		itemsPerPub int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		ch := New[int](Options{
			MinBytes: 512,
			MaxBytes: 2048, // Forces frequent backpressure
		})

		var totalPushed atomic.Int64
		var totalPopped atomic.Int64
		var wg sync.WaitGroup

		// Launch producers
		for p := 0; p < s.producers; p++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < s.itemsPerPub; i++ {
					if err := ch.Push(ctx, i); err != nil {
						return
					}
					totalPushed.Add(1)
				}
			}()
		}

		// Launch consumers
		for c := 0; c < s.consumers; c++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					_, err := ch.Pop(ctx)
					if err != nil {
						return
					}
					totalPopped.Add(1)
				}
			}()
		}

		// Wait for producers to finish
		time.Sleep(100 * time.Millisecond)
		_ = ch.Close()

		wg.Wait()
		require.Equal(t, totalPushed.Load(), totalPopped.Load())
	}

	t.Run("concurrent_producers_and_consumers_under_race", func(t *testing.T) {
		check(t, testScenario{
			name:        "4 producers, 4 consumers, tight buffer",
			producers:   4,
			consumers:   4,
			itemsPerPub: 500,
		})
	})
}
