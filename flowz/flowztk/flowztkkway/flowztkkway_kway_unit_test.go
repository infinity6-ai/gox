package flowztkkway_test

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkway"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreconfig"
)

func intLess(a, b int) bool {
	return a < b
}

func TestUnitKWay(t *testing.T) {
	type testScenario struct {
		inputItems    []int
		batchSize     int
		splitsOrdered bool
		splitsStatic  optionalz.Optional[bool]
		elemOrdered   bool
		opts          flowztkkway.Options[int]
		wantErr       string
		wantItems     []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.inputItems, s.batchSize)
		reconfigured := flowztkreconfig.Reconfig(src, flowztkreconfig.Options{
			SplitsOrdered:   optionalz.Present(s.splitsOrdered),
			SplitsStatic:    s.splitsStatic,
			ElementsOrdered: optionalz.Present(s.elemOrdered),
		})

		pipe, err := flowztkkway.KWay(reconfigured, s.opts)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			require.Nil(t, pipe)
			return
		}
		require.NoError(t, err)
		require.NotNil(t, pipe)

		require.True(t, pipe.IsSplitsOrdered())
		require.True(t, pipe.IsSplitsStatic())
		require.True(t, pipe.IsElementsOrdered())

		var gathered []int
		var splitBuf [2]flowz.Split[int]

		for {
			n, rErr := pipe.ReadSplits(ctx, splitBuf[:])
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
			if n == 0 {
				break
			}

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				defer sp.Close()

				require.True(t, sp.IsOrdered())

				elemBuf := make([]int, 4)
				for {
					en, eErr := sp.Read(ctx, elemBuf, len(elemBuf))
					if en > 0 {
						gathered = append(gathered, elemBuf[:en]...)
					}
					if eErr == io.EOF {
						break
					}
					require.NoError(t, eErr)
				}
			}
		}

		require.Equal(t, s.wantItems, gathered)
	}

	t.Run("Fails when Less function is nil", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    []int{1, 2, 3},
			batchSize:     1,
			splitsOrdered: false,
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: nil},
			wantErr:       "Less function is required",
		})
	})

	t.Run("Fails when input elements are not ordered", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    []int{3, 1, 2},
			batchSize:     1,
			splitsOrdered: false,
			elemOrdered:   false,
			opts:          flowztkkway.Options[int]{Less: intLess},
			wantErr:       "elements are not ordered",
		})
	})

	t.Run("Fails when input splits are dynamic/rolling", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    []int{1, 2, 3},
			batchSize:     1,
			splitsOrdered: false,
			splitsStatic:  optionalz.Present(false),
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: intLess},
			wantErr:       "splits are not static",
		})
	})

	t.Run("Bypasses heap when splits are already ordered", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    []int{1, 2, 3, 4, 5},
			batchSize:     2,
			splitsOrdered: true,
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: intLess},
			wantItems:     []int{1, 2, 3, 4, 5},
		})
	})

	t.Run("Empty input pipe yields zero splits and EOF", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    nil,
			batchSize:     1,
			splitsOrdered: false,
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: intLess},
			wantItems:     nil,
		})
	})

	t.Run("Single split passes through directly", func(t *testing.T) {
		check(t, testScenario{
			inputItems:    []int{1, 2, 3},
			batchSize:     10,
			splitsOrdered: false,
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: intLess},
			wantItems:     []int{1, 2, 3},
		})
	})

	t.Run("Multiple unordered splits merge into globally sorted output", func(t *testing.T) {
		// Three splits: [1, 4, 7], [2, 5, 8], [3, 6, 9]
		// sliceflowz with batchSize=3 on [1, 4, 7, 2, 5, 8, 3, 6, 9] creates 3 internally sorted splits
		check(t, testScenario{
			inputItems:    []int{1, 4, 7, 2, 5, 8, 3, 6, 9},
			batchSize:     3,
			splitsOrdered: false,
			elemOrdered:   true,
			opts:          flowztkkway.Options[int]{Less: intLess, BatchSize: 2},
			wantItems:     []int{1, 2, 3, 4, 5, 6, 7, 8, 9},
		})
	})
}

func TestUnitKWayN(t *testing.T) {
	type testScenario struct {
		pipes   []flowz.Pipe[int]
		opts    flowztkkway.Options[int]
		wantErr string
		want    []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		pipe, err := flowztkkway.KWayN(s.pipes, s.opts)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			require.Nil(t, pipe)
			return
		}
		require.NoError(t, err)
		require.NotNil(t, pipe)

		require.True(t, pipe.IsSplitsOrdered())
		require.True(t, pipe.IsElementsOrdered())

		var gathered []int
		var splitBuf [2]flowz.Split[int]

		for {
			n, rErr := pipe.ReadSplits(ctx, splitBuf[:])
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
			if n == 0 {
				break
			}

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				defer sp.Close()

				elemBuf := make([]int, 4)
				for {
					en, eErr := sp.Read(ctx, elemBuf, len(elemBuf))
					if en > 0 {
						gathered = append(gathered, elemBuf[:en]...)
					}
					if eErr == io.EOF {
						break
					}
					require.NoError(t, eErr)
				}
			}
		}

		require.Equal(t, s.want, gathered)
	}

	t.Run("Zero input pipes returns empty pipe", func(t *testing.T) {
		check(t, testScenario{
			pipes: nil,
			opts:  flowztkkway.Options[int]{Less: intLess},
			want:  nil,
		})
	})

	t.Run("Fails when Less is nil", func(t *testing.T) {
		check(t, testScenario{
			pipes:   []flowz.Pipe[int]{sliceflowz.NewPipe([]int{1}, 1)},
			opts:    flowztkkway.Options[int]{Less: nil},
			wantErr: "Less function is required",
		})
	})

	t.Run("Fails when one pipe has unordered elements", func(t *testing.T) {
		p1 := sliceflowz.NewPipe([]int{1, 2}, 2)
		p2 := flowztkreconfig.Reconfig(sliceflowz.NewPipe([]int{3, 1}, 2), flowztkreconfig.Options{
			ElementsOrdered: optionalz.Present(false),
		})

		check(t, testScenario{
			pipes:   []flowz.Pipe[int]{p1, p2},
			opts:    flowztkkway.Options[int]{Less: intLess},
			wantErr: "elements are not ordered",
		})
	})

	t.Run("Fails when one pipe has dynamic splits", func(t *testing.T) {
		p1 := sliceflowz.NewPipe([]int{1, 2}, 2)
		p2 := flowztkreconfig.Reconfig(sliceflowz.NewPipe([]int{3, 4}, 2), flowztkreconfig.Options{
			SplitsStatic: optionalz.Present(false),
		})

		check(t, testScenario{
			pipes:   []flowz.Pipe[int]{p1, p2},
			opts:    flowztkkway.Options[int]{Less: intLess},
			wantErr: "splits are not static",
		})
	})

	t.Run("Single pipe delegates cleanly", func(t *testing.T) {
		p := sliceflowz.NewPipe([]int{1, 3, 5}, 1)
		check(t, testScenario{
			pipes: []flowz.Pipe[int]{p},
			opts:  flowztkkway.Options[int]{Less: intLess},
			want:  []int{1, 3, 5},
		})
	})

	t.Run("Multiple pipes with various splits merge into one sorted stream", func(t *testing.T) {
		// Pipe 1: [1, 7, 10] in splits of 2 -> [1, 7], [10]
		p1 := sliceflowz.NewPipe([]int{1, 7, 10}, 2)

		// Pipe 2: [2, 5, 8] with unordered splits
		p2 := flowztkreconfig.Reconfig(sliceflowz.NewPipe([]int{2, 5, 8}, 1), flowztkreconfig.Options{
			SplitsOrdered: optionalz.Present(false),
		})

		// Pipe 3: [3, 4, 9] in 1 split
		p3 := sliceflowz.NewPipe([]int{3, 4, 9}, 3)

		check(t, testScenario{
			pipes: []flowz.Pipe[int]{p1, p2, p3},
			opts:  flowztkkway.Options[int]{Less: intLess, BatchSize: 2},
			want:  []int{1, 2, 3, 4, 5, 7, 8, 9, 10},
		})
	})
}

func TestUnitKWayEdgeCases(t *testing.T) {
	ctx := context.Background()

	// 1. Peek does not advance cursor
	p := flowztkreconfig.Reconfig(sliceflowz.NewPipe([]int{2, 4, 1, 3}, 2), flowztkreconfig.Options{
		SplitsOrdered: optionalz.Present(false),
	})
	kpipe, err := flowztkkway.KWay(p, flowztkkway.Options[int]{Less: intLess})
	require.NoError(t, err)

	var splitBuf [1]flowz.Split[int]
	n, err := kpipe.ReadSplits(ctx, splitBuf[:])
	require.NoError(t, err)
	require.Equal(t, 1, n)

	sp := splitBuf[0]
	defer sp.Close()

	var peekBuf [2]int
	pn, pErr := sp.Peek(ctx, peekBuf[:])
	require.NoError(t, pErr)
	require.Equal(t, 2, pn)
	require.Equal(t, []int{1, 2}, peekBuf[:pn])

	// Read should read from start including peeked items
	var readBuf [4]int
	rn, rErr := sp.Read(ctx, readBuf[:], 4)
	require.NoError(t, rErr)
	require.Equal(t, 4, rn)
	require.Equal(t, []int{1, 2, 3, 4}, readBuf[:rn])

	// 2. Sizer implementation
	sizer, ok := sp.(element.Sizer)
	require.True(t, ok)
	require.GreaterOrEqual(t, sizer.ByteSize(), 0)

	// 3. ReadinessAware and metadata
	require.Equal(t, 0, kpipe.IsReadyNewSplits()) // split already emitted
	total, ok := kpipe.GetSplitTotal().Get()
	require.True(t, ok)
	require.Equal(t, 0, total) // exhausted

	// Subsequent ReadSplits returns EOF
	n, err = kpipe.ReadSplits(ctx, splitBuf[:])
	require.Equal(t, 0, n)
	require.Equal(t, io.EOF, err)
}

type trackSplit struct {
	flowz.Split[int]
	closed bool
}

func (ts *trackSplit) Close() error {
	ts.closed = true
	return nil
}

type failingPipe struct {
	flowz.Pipe[int]
	split     flowz.Split[int]
	callCount int
}

func (fp *failingPipe) ReadSplits(ctx context.Context, dst []flowz.Split[int]) (int, error) {
	fp.callCount++
	if fp.callCount == 1 {
		dst[0] = fp.split
		return 1, nil
	}
	return 0, io.ErrUnexpectedEOF
}

func TestUnitKWayDeferzCleanupOnReadSplitsError(t *testing.T) {
	ctx := context.Background()
	rawSp := flowz.NewSliceSplit([]int{1, 2}, true)
	ts := &trackSplit{Split: rawSp}

	basePipe := flowztkreconfig.Reconfig(sliceflowz.NewPipe([]int{1, 2}, 2), flowztkreconfig.Options{
		SplitsOrdered: optionalz.Present(false),
	})
	mockPipe := &failingPipe{
		Pipe:  basePipe,
		split: ts,
	}

	kpipe, err := flowztkkway.KWay(mockPipe, flowztkkway.Options[int]{Less: intLess})
	require.NoError(t, err)

	var splitBuf [1]flowz.Split[int]
	_, rErr := kpipe.ReadSplits(ctx, splitBuf[:])
	require.Error(t, rErr)
	require.True(t, ts.closed, "deferz must close previously read splits when upstream ReadSplits errors")
}
