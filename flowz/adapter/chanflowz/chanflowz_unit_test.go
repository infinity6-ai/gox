package chanflowz_test

import . "github.com/infinity6-ai/gox/flowz/adapter/chanflowz"

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitChanPipeFromChan(t *testing.T) {
	type testScenario struct {
		name          string
		items         []int
		batchSize     int
		bufCap        int
		expectBatches int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		ch := make(chan int, s.bufCap)
		for _, item := range s.items {
			ch <- item
		}
		close(ch)

		p := FromChan(ch, FromOptions{
			BatchSize: s.batchSize,
		})

		require.True(t, p.IsSplitsOrdered())
		require.False(t, p.IsSplitsStatic())
		require.True(t, p.IsElementsOrdered())

		if len(s.items) > 0 {
			count, known := p.GetSplitTotal().Get()
			require.False(t, known)
			require.Equal(t, 0, count)
		} else {
			count, known := p.GetSplitTotal().Get()
			require.True(t, known)
			require.Equal(t, 0, count)
		}

		var collected []int
		var batches int

		dst := make([]flowz.Split[int], 4)
		for {
			n, err := p.ReadSplits(ctx, dst)
			if err == io.EOF {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				batches++
				sp := dst[i]
				buf := make([]int, 64)
				for {
					nr, rErr := sp.Read(ctx, buf, len(buf))
					if nr > 0 {
						collected = append(collected, buf[:nr]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, s.items, collected)
		require.Equal(t, s.expectBatches, batches)
	}

	t.Run("buffered channel with 10 items packed into batches of 3", func(t *testing.T) {
		check(t, testScenario{
			name:          "buffered channel with 10 items packed into batches of 3",
			items:         []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			batchSize:     3,
			bufCap:        10,
			expectBatches: 4, // 3, 3, 3, 1
		})
	})

	t.Run("empty closed channel returns EOF immediately", func(t *testing.T) {
		check(t, testScenario{
			name:          "empty closed channel returns EOF immediately",
			items:         nil,
			batchSize:     10,
			bufCap:        0,
			expectBatches: 0,
		})
	})
}

func TestUnitChanPipeFromChanReadiness(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		// Buffered channel readiness
		ch := make(chan string, 10)
		p := FromChan(ch, FromOptions{BatchSize: 4})

		readyAware, ok := p.(flowz.ReadinessAware)
		require.True(t, ok)

		require.Equal(t, 0, readyAware.IsReadyNewSplits())
		require.Equal(t, 0, readyAware.IsReadyToRead())
		require.False(t, readyAware.IsFull())

		ch <- "a"
		ch <- "b"
		require.Equal(t, 1, readyAware.IsReadyNewSplits())
		require.Equal(t, 2, readyAware.IsReadyToRead())

		ch <- "c"
		ch <- "d"
		ch <- "e" // total 5 items, batchSize 4 -> 2 splits
		require.Equal(t, 2, readyAware.IsReadyNewSplits())
		require.Equal(t, 5, readyAware.IsReadyToRead())

		// Unbuffered channel readiness
		unbufferedCh := make(chan string)
		unbufP := FromChan(unbufferedCh, FromOptions{})
		unbufRA, ok := unbufP.(flowz.ReadinessAware)
		require.True(t, ok)
		require.Equal(t, 1, unbufRA.IsReadyNewSplits())
		require.Equal(t, 1, unbufRA.IsReadyToRead())
	}

	t.Run("readiness reflects channel buffer fill state", func(t *testing.T) {
		check(t, testScenario{
			name: "readiness reflects channel buffer fill state",
		})
	})
}

func TestUnitChanPipeFromChanCancellation(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // immediately cancelled

		ch := make(chan int) // unbuffered, no sender
		p := FromChan(ch, FromOptions{})

		dst := make([]flowz.Split[int], 1)
		_, err := p.ReadSplits(ctx, dst)
		require.ErrorIs(t, err, context.Canceled)
	}

	t.Run("cancelled context aborts waiting for items", func(t *testing.T) {
		check(t, testScenario{
			name: "cancelled context aborts waiting for items",
		})
	})
}

func TestUnitChanPipeConcurrentProducer(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		ch := make(chan int, 5)
		p := FromChan(ch, FromOptions{BatchSize: 10})

		// Async producer feeding channel over time
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 1; i <= 20; i++ {
				ch <- i
				time.Sleep(1 * time.Millisecond)
			}
			close(ch)
		}()

		var collected []int
		dst := make([]flowz.Split[int], 2)
		for {
			n, err := p.ReadSplits(ctx, dst)
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			for i := 0; i < n; i++ {
				sp := dst[i]
				buf := make([]int, 16)
				for {
					nr, rErr := sp.Read(ctx, buf, len(buf))
					if nr > 0 {
						collected = append(collected, buf[:nr]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		wg.Wait()
		require.Equal(t, 20, len(collected))
		for i := 1; i <= 20; i++ {
			require.Equal(t, i, collected[i-1])
		}
	}

	t.Run("async producer gradually feeding channel to FromChan", func(t *testing.T) {
		check(t, testScenario{
			name: "async producer gradually feeding channel to FromChan",
		})
	})
}
