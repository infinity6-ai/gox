package flowztkbuffer_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkbuffer"

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitBufferTransform(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
		batchSize int
		minBytes  int64
		maxBytes  int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		items := make([]int, s.itemCount)
		for i := range items {
			items[i] = i
		}

		src := sliceflowz.NewPipe(items, s.batchSize)
		bufPipe := Buffer(src, BufferOptions{
			MinBytes: s.minBytes,
			MaxBytes: s.maxBytes,
		})

		readyAware, ok := bufPipe.(flowz.ReadinessAware)
		require.True(t, ok)
		require.False(t, readyAware.IsFull())

		var gathered []int
		splitBuf := make([]flowz.Split[int], 2)

		for {
			n, err := bufPipe.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]int, s.batchSize*2)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						gathered = append(gathered, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Len(t, gathered, s.itemCount)
		for i := 0; i < s.itemCount; i++ {
			require.Equal(t, i, gathered[i])
		}
	}

	t.Run("buffers_splits_transparently", func(t *testing.T) {
		check(t, testScenario{
			name:      "100 items through byte-bounded buffer",
			itemCount: 100,
			batchSize: 10,
			minBytes:  1024,
			maxBytes:  64 * 1024,
		})
	})
}
