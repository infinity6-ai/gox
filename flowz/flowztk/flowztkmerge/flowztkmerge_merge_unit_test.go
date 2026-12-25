package flowztkmerge_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkmerge"

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitMergeEdgeCases(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// 1. Zero inputs returns emptyPipe immediately yielding EOF
		empty := Merge[int]()
		var splitBuf [1]flowz.Split[int]
		n, err := empty.ReadSplits(ctx, splitBuf[:])
		require.Equal(t, 0, n)
		require.Equal(t, io.EOF, err)

		// 2. Single input returns the input pipe directly
		singleSrc := sliceflowz.NewPipe([]int{1, 2, 3}, 10)
		singleMerged := Merge(singleSrc)
		require.Equal(t, singleSrc, singleMerged)
	}

	t.Run("handles_zero_and_single_inputs", func(t *testing.T) {
		check(t, testScenario{name: "zero and single input"})
	})
}

func TestUnitMergeMultiBranch(t *testing.T) {
	type testScenario struct {
		name          string
		branchAItems  []int
		branchBItems  []int
		expectedTotal int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		pipeA := sliceflowz.NewPipe(s.branchAItems, 2)
		pipeB := sliceflowz.NewPipe(s.branchBItems, 2)

		merged := Merge(pipeA, pipeB)

		readyAware, ok := merged.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)

		var gathered []int
		splitBuf := make([]flowz.Split[int], 2)

		for {
			n, err := merged.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]int, 4)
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

		require.Len(t, gathered, s.expectedTotal)
	}

	t.Run("merges_multiple_branches_without_loss", func(t *testing.T) {
		check(t, testScenario{
			name:          "merge two branches of 10 items",
			branchAItems:  []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			branchBItems:  []int{11, 12, 13, 14, 15, 16, 17, 18, 19, 20},
			expectedTotal: 20,
		})
	})
}
