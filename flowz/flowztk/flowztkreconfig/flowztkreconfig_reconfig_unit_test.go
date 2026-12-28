package flowztkreconfig_test

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreconfig"
)

func TestUnitReconfig(t *testing.T) {
	type testScenario struct {
		inputItems         []int
		batchSize          int
		opts               flowztkreconfig.Options
		wantName           string
		wantSplitTotal     optionalz.Optional[int]
		wantSplitsOrdered  bool
		wantElemOrdered    bool
		wantFirstSplitElem optionalz.Optional[int]
		wantItems          []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		src := sliceflowz.NewPipe(s.inputItems, s.batchSize)
		pipe := flowztkreconfig.Reconfig(src, s.opts)

		require.Equal(t, s.wantName, pipe.GetName())

		gotSplitTotal := pipe.GetSplitTotal()
		require.Equal(t, s.wantSplitTotal.IsPresent(), gotSplitTotal.IsPresent())
		if s.wantSplitTotal.IsPresent() {
			require.Equal(t, s.wantSplitTotal.Must(), gotSplitTotal.Must())
		}

		require.Equal(t, s.wantSplitsOrdered, pipe.IsSplitsOrdered())
		require.Equal(t, s.wantElemOrdered, pipe.IsElementsOrdered())

		// Test readiness pass-through
		require.Equal(t, src.IsReadyNewSplits(), pipe.IsReadyNewSplits())
		require.Equal(t, src.IsReadyToRead(), pipe.IsReadyToRead())
		require.Equal(t, src.IsFull(), pipe.IsFull())

		// Read splits and verify
		var collectedItems []int
		firstSplitChecked := false

		for {
			var splitBuf [2]flowz.Split[int]
			n, err := pipe.ReadSplits(ctx, splitBuf[:])
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			if n == 0 {
				break
			}

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				defer sp.Close()

				require.Equal(t, s.wantElemOrdered, sp.IsOrdered())

				if !firstSplitChecked {
					firstSplitChecked = true
					elemTot := sp.ElementTotal()
					require.Equal(t, s.wantFirstSplitElem.IsPresent(), elemTot.IsPresent())
					if s.wantFirstSplitElem.IsPresent() {
						require.Equal(t, s.wantFirstSplitElem.Must(), elemTot.Must())
					}

					// Verify Peek works without advancing cursor
					var peekBuf [1]int
					pn, pErr := sp.Peek(ctx, peekBuf[:])
					if len(s.inputItems) > 0 {
						require.NoError(t, pErr)
						require.Equal(t, 1, pn)
						require.Equal(t, s.inputItems[0], peekBuf[0])
					}
				}

				// Read elements from this split
				elemBuf := make([]int, 4)
				for {
					en, rErr := sp.Read(ctx, elemBuf, len(elemBuf))
					if en > 0 {
						collectedItems = append(collectedItems, elemBuf[:en]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
			}
		}

		require.Equal(t, s.wantItems, collectedItems)

		// Check telemetry
		metrics := pipe.GetMetrics()
		if len(s.inputItems) > 0 {
			require.Greater(t, metrics.ElementsOut, int64(0))
		}
	}

	t.Run("Passthrough preserves upstream metadata and elements", func(t *testing.T) {
		check(t, testScenario{
			inputItems:         []int{1, 2, 3, 4, 5},
			batchSize:          2,
			opts:               flowztkreconfig.Options{},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(3),
			wantSplitsOrdered:  true,
			wantElemOrdered:    true,
			wantFirstSplitElem: optionalz.Present(2),
			wantItems:          []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Custom stage name option", func(t *testing.T) {
		check(t, testScenario{
			inputItems:         []int{10, 20},
			batchSize:          2,
			opts:               flowztkreconfig.Options{Name: "my_reconfig_stage"},
			wantName:           "my_reconfig_stage",
			wantSplitTotal:     optionalz.Present(1),
			wantSplitsOrdered:  true,
			wantElemOrdered:    true,
			wantFirstSplitElem: optionalz.Present(2),
			wantItems:          []int{10, 20},
		})
	})

	t.Run("Static pipe config overrides split total and ordering", func(t *testing.T) {
		check(t, testScenario{
			inputItems: []int{1, 2, 3},
			batchSize:  1,
			opts: flowztkreconfig.Options{
				Pipe: flowztkreconfig.PipeConfig{
					SplitTotal:      optionalz.Present(100),
					SplitsOrdered:   optionalz.Present(false),
					ElementsOrdered: optionalz.Present(false),
				},
			},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(100),
			wantSplitsOrdered:  false,
			wantElemOrdered:    false,
			wantFirstSplitElem: optionalz.Present(1),
			wantItems:          []int{1, 2, 3},
		})
	})

	t.Run("Dynamic BeforePipe takes precedence over static config", func(t *testing.T) {
		check(t, testScenario{
			inputItems: []int{7, 8, 9},
			batchSize:  2,
			opts: flowztkreconfig.Options{
				Pipe: flowztkreconfig.PipeConfig{
					SplitTotal:      optionalz.Present(10),
					SplitsOrdered:   optionalz.Present(true),
					ElementsOrdered: optionalz.Present(true),
				},
				BeforePipe: func(ctx context.Context, pipe flowz.PipeInfo) flowztkreconfig.PipeConfig {
					return flowztkreconfig.PipeConfig{
						SplitTotal:      optionalz.Present(42),
						SplitsOrdered:   optionalz.Present(false),
						ElementsOrdered: optionalz.Present(false),
					}
				},
			},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(42),
			wantSplitsOrdered:  false,
			wantElemOrdered:    false,
			wantFirstSplitElem: optionalz.Present(2),
			wantItems:          []int{7, 8, 9},
		})
	})

	t.Run("Static split config overrides element total", func(t *testing.T) {
		check(t, testScenario{
			inputItems: []int{100, 200},
			batchSize:  2,
			opts: flowztkreconfig.Options{
				Split: flowztkreconfig.SplitConfig{
					ElementTotal: optionalz.Present(999),
				},
			},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(1),
			wantSplitsOrdered:  true,
			wantElemOrdered:    true,
			wantFirstSplitElem: optionalz.Present(999),
			wantItems:          []int{100, 200},
		})
	})

	t.Run("Dynamic BeforeSplit takes precedence over static split config", func(t *testing.T) {
		check(t, testScenario{
			inputItems: []int{1, 2, 3, 4},
			batchSize:  2,
			opts: flowztkreconfig.Options{
				Split: flowztkreconfig.SplitConfig{
					ElementTotal: optionalz.Present(111),
				},
				BeforeSplit: func(ctx context.Context, pipe flowz.PipeInfo, split flowz.SplitInfo) flowztkreconfig.SplitConfig {
					rawCount := split.ElementTotal().Must()
					return flowztkreconfig.SplitConfig{
						ElementTotal: optionalz.Present(rawCount * 5),
					}
				},
			},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(2),
			wantSplitsOrdered:  true,
			wantElemOrdered:    true,
			wantFirstSplitElem: optionalz.Present(10), // 2 * 5
			wantItems:          []int{1, 2, 3, 4},
		})
	})

	t.Run("Empty input streams to completion cleanly", func(t *testing.T) {
		check(t, testScenario{
			inputItems:         nil,
			batchSize:          1,
			opts:               flowztkreconfig.Options{},
			wantName:           "reconfig(slice_pipe[int])",
			wantSplitTotal:     optionalz.Present(0),
			wantSplitsOrdered:  true,
			wantElemOrdered:    true,
			wantFirstSplitElem: optionalz.Empty[int](),
			wantItems:          nil,
		})
	})
}

func TestUnitReconfigEdgeCases(t *testing.T) {
	ctx := context.Background()
	src := sliceflowz.NewPipe([]int{1, 2}, 2)
	pipe := flowztkreconfig.New(src, flowztkreconfig.Options{})

	// Zero-length dst slice to ReadSplits
	n, err := pipe.ReadSplits(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, 0, n)

	var emptyBuf [0]flowz.Split[int]
	n, err = pipe.ReadSplits(ctx, emptyBuf[:])
	require.NoError(t, err)
	require.Equal(t, 0, n)
}
