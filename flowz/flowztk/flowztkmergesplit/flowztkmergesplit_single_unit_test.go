package flowztkmergesplit_test

import (
	"context"
	"io"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreconfig"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmergesplit"
	"github.com/stretchr/testify/require"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
)

func TestUnitSingleEmpty(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// 0 pipes provided
		single := flowztkmergesplit.Single[int]()

		require.True(t, single.IsElementsOrdered())
		require.False(t, single.IsSplitsOrdered())
		
		total, ok := single.GetSplitTotal().Get()
		require.True(t, ok)
		require.Equal(t, 1, total)

		var splitBuf [1]flowz.Split[int]
		n, err := single.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		// Second call should return EOF
		var splitBuf2 [1]flowz.Split[int]
		n2, err2 := single.ReadSplits(ctx, splitBuf2[:])
		require.Equal(t, 0, n2)
		require.Equal(t, io.EOF, err2)

		sp := splitBuf[0]
		elemTotal, ok := sp.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, 0, elemTotal)
		require.True(t, sp.IsOrdered())

		// Read should return 0, io.EOF immediately
		out := make([]int, 10)
		n3, err3 := sp.Read(ctx, out, 10)
		require.Equal(t, 0, n3)
		require.Equal(t, io.EOF, err3)

		require.NoError(t, sp.Close())
	}

	t.Run("zero inputs returns one empty split", func(t *testing.T) {
		check(t, testScenario{name: "zero inputs"})
	})
}

func TestUnitSingleOrderingRules(t *testing.T) {
	type testScenario struct {
		name             string
		pipes            []flowz.Pipe[int]
		wantSplitsOrder  bool
		wantElementOrder bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		
		single := flowztkmergesplit.Single(s.pipes...)
		require.Equal(t, s.wantSplitsOrder, single.IsSplitsOrdered())
		require.Equal(t, s.wantElementOrder, single.IsElementsOrdered())
	}

	createPipe := func(splitsOrdered, elementsOrdered bool) flowz.Pipe[int] {
		p := sliceflowz.NewPipe([]int{1, 2}, 2)
		return flowztkreconfig.Reconfig(p, flowztkreconfig.Options{
			SplitsOrdered:   optionalz.Present(splitsOrdered),
			ElementsOrdered: optionalz.Present(elementsOrdered),
		})
	}

	t.Run("one pipe, ordered", func(t *testing.T) {
		check(t, testScenario{
			name:             "one pipe ordered",
			pipes:            []flowz.Pipe[int]{createPipe(true, true)},
			wantSplitsOrder:  true,
			wantElementOrder: true,
		})
	})

	t.Run("one pipe, splits unordered", func(t *testing.T) {
		check(t, testScenario{
			name:             "one pipe splits unordered",
			pipes:            []flowz.Pipe[int]{createPipe(false, true)},
			wantSplitsOrder:  false,
			wantElementOrder: true,
		})
	})

	t.Run("multiple pipes, all ordered", func(t *testing.T) {
		check(t, testScenario{
			name:             "multiple pipes all ordered",
			pipes:            []flowz.Pipe[int]{createPipe(true, true), createPipe(true, true)},
			wantSplitsOrder:  false, // > 1 pipe -> false splits order
			wantElementOrder: true,
		})
	})

	t.Run("multiple pipes, one elements unordered", func(t *testing.T) {
		check(t, testScenario{
			name:             "multiple pipes one elements unordered",
			pipes:            []flowz.Pipe[int]{createPipe(true, true), createPipe(true, false)},
			wantSplitsOrder:  false,
			wantElementOrder: false, // any false -> false elements order
		})
	})
}

func TestUnitSingleMultiplePipes(t *testing.T) {
	type testScenario struct {
		name          string
		branchAItems  []int
		branchBItems  []int
		branchCItems  []int
		expectedItems []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		// 3 items per split to force multiple splits per pipe
		pipeA := sliceflowz.NewPipe(s.branchAItems, 3)
		pipeB := sliceflowz.NewPipe(s.branchBItems, 3)
		pipeC := sliceflowz.NewPipe(s.branchCItems, 3)

		single := flowztkmergesplit.Single(pipeA, pipeB, pipeC)

		var splitBuf [1]flowz.Split[int]
		n, err := single.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		var gathered []int
		dst := make([]int, 4) // small chunk to force multiple reads per split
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

		require.Equal(t, s.expectedItems, gathered)
	}

	t.Run("merges_three_branches_sequentially", func(t *testing.T) {
		check(t, testScenario{
			name:          "merge 3 branches sequentially",
			branchAItems:  []int{1, 2, 3, 4, 5},
			branchBItems:  []int{6, 7},
			branchCItems:  []int{8, 9, 10, 11},
			expectedItems: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11},
		})
	})

	t.Run("merges_with_empty_pipes", func(t *testing.T) {
		check(t, testScenario{
			name:          "empty pipes mixed with data",
			branchAItems:  []int{},
			branchBItems:  []int{1, 2},
			branchCItems:  []int{},
			expectedItems: []int{1, 2},
		})
	})
}

func TestUnitSinglePeekAndDiscard(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		pipeA := sliceflowz.NewPipe([]int{1, 2, 3}, 2)
		pipeB := sliceflowz.NewPipe([]int{4, 5, 6}, 2)

		single := flowztkmergesplit.Single(pipeA, pipeB)

		var splitBuf [1]flowz.Split[int]
		n, err := single.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		
		// Peek first 2 items
		peekBuf := make([]int, 2)
		pN, pErr := sp.Peek(ctx, peekBuf)
		require.NoError(t, pErr)
		require.Equal(t, 2, pN)
		require.Equal(t, []int{1, 2}, peekBuf)

		// Discard 3 items (out = nil)
		dN, dErr := sp.Read(ctx, nil, 3)
		require.NoError(t, dErr)
		require.Equal(t, 3, dN)

		// Peek remaining
		peekBuf2 := make([]int, 5)
		pN2, pErr2 := sp.Peek(ctx, peekBuf2)
		require.NoError(t, pErr2) // Not EOF yet
		require.Equal(t, 3, pN2)
		require.Equal(t, []int{4, 5, 6}, peekBuf2[:3])

		// Read remaining
		outBuf := make([]int, 10)
		rN, rErr := sp.Read(ctx, outBuf, 10)
		require.NoError(t, rErr) // MemoryFetcher returns nil when written > 0
		require.Equal(t, 3, rN)
		require.Equal(t, []int{4, 5, 6}, outBuf[:3])

		// Final read should return 0, io.EOF
		finalN, finalErr := sp.Read(ctx, outBuf, 10)
		require.Equal(t, io.EOF, finalErr)
		require.Equal(t, 0, finalN)

		require.NoError(t, sp.Close())
	}

	t.Run("supports peek and discard across splits", func(t *testing.T) {
		check(t, testScenario{name: "peek and discard"})
	})
}
