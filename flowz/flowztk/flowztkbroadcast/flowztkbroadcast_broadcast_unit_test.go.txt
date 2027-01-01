package flowztkbroadcast_test

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkbroadcast"
	"github.com/stretchr/testify/require"
)

func drain(ctx context.Context, t *testing.T, p flowz.Pipe[int], batchSize int) []int {
	var gathered []int
	splitBuf := make([]flowz.Split[int], 2)
	for {
		n, err := p.ReadSplits(ctx, splitBuf)
		if err == io.EOF && n == 0 {
			break
		}
		require.NoError(t, err)
		for i := 0; i < n; i++ {
			sp := splitBuf[i]
			dst := make([]int, batchSize*2)
			for {
				rn, rErr := sp.Read(ctx, dst, len(dst))
				if rn > 0 {
					gathered = append(gathered, dst[:rn]...)
				}
				if rErr == io.EOF {
					break
				}
				require.NoError(t, rErr)
			}
			require.NoError(t, sp.Close())
		}
	}
	return gathered
}

func TestUnitBroadcast(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
		batchSize int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i + 1
		}

		src := sliceflowz.NewPipe(items, s.batchSize)
		b1, b2 := Broadcast(src)

		var res1, res2 []int
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			res1 = drain(ctx, t, b1, s.batchSize)
		}()

		go func() {
			defer wg.Done()
			res2 = drain(ctx, t, b2, s.batchSize)
		}()

		wg.Wait()

		require.Equal(t, items, res1)
		require.Equal(t, items, res2)

		m1 := b1.GetMetrics()
		m2 := b2.GetMetrics()

		require.Equal(t, int64(s.itemCount), m1.ElementsIn)
		require.Equal(t, int64(s.itemCount), m1.ElementsOut)
		require.Equal(t, int64(s.itemCount), m2.ElementsIn)
		require.Equal(t, int64(s.itemCount), m2.ElementsOut)
	}

	t.Run("Scenario_Concurrent_Drain", func(t *testing.T) {
		check(t, testScenario{
			name:      "broadcast 200 items in batches of 5 concurrently",
			itemCount: 200,
			batchSize: 5,
		})
	})
	
	t.Run("Scenario_Slow_Branch_Backpressure", func(t *testing.T) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		// 1005 items at 1 item per split means 1005 splits.
		// The queue limit is 1000. So backpressure must trigger!
		itemCount := 1005
		items := make([]int, itemCount)
		for i := range items {
			items[i] = i + 1
		}

		src := sliceflowz.NewPipe(items, 1)
		b1, b2 := Broadcast(src)

		// Branch 1 consumes as fast as possible.
		// Branch 2 sleeps for 50ms before starting.
		// If backpressure works, Branch 1 will block after queueing 1000 splits for Branch 2,
		// and will only resume once Branch 2 starts consuming.

		var res1, res2 []int
		var wg sync.WaitGroup
		wg.Add(2)

		go func() {
			defer wg.Done()
			res1 = drain(ctx, t, b1, 1)
		}()

		go func() {
			defer wg.Done()
			time.Sleep(50 * time.Millisecond)
			res2 = drain(ctx, t, b2, 1)
		}()

		wg.Wait()

		require.Equal(t, items, res1)
		require.Equal(t, items, res2)
		require.Equal(t, int64(itemCount), b1.GetMetrics().ElementsIn)
		require.Equal(t, int64(itemCount), b2.GetMetrics().ElementsOut)
	})
}
