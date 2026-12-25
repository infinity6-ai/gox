package flowztkbroadcast_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkbroadcast"

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitBroadcast(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
		batchSize int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i + 1
		}

		src := sliceflowz.NewPipe(items, s.batchSize)
		b1, b2 := Broadcast(src)

		drain := func(p flowz.Pipe[int]) []int {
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
					dst := make([]int, s.batchSize*2)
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

		res1 := drain(b1)
		res2 := drain(b2)

		require.Equal(t, items, res1)
		require.Equal(t, items, res2)
	}

	t.Run("fans_out_identical_streams_to_both_branches", func(t *testing.T) {
		check(t, testScenario{
			name:      "broadcast 20 items in batches of 5",
			itemCount: 20,
			batchSize: 5,
		})
	})
}
