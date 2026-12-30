package flowztktransform_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/stretchr/testify/require"
)

func TestUnitTransformV2(t *testing.T) {
	type testScenario struct {
		name       string
		input      []int
		splitSize  int
		multiplier int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		var beginPipeCalls atomic.Int32
		var closePipeCalls atomic.Int32
		var beginSplitsCalls atomic.Int32
		var closeSplitCalls atomic.Int32

		src := sliceflowz.NewPipe(s.input, s.splitSize)

		opts := Options[int, int, *int, *int]{
			Name: "test_transform_v2",
			BeginPipe: func(ctx context.Context, params PipeParams) (PipeConfig[*int], error) {
				beginPipeCalls.Add(1)
				require.NotNil(t, params.InputPipe)
				require.NotNil(t, params.OutputPipe)
				multiplier := s.multiplier
				return PipeConfig[*int]{
					SplitsOrdered:   true,
					ElementsOrdered: true,
					State:           &multiplier,
				}, nil
			},
			ClosePipe: func(ctx context.Context, state PipeState[*int]) {
				closePipeCalls.Add(1)
				require.NotNil(t, state.Params.InputPipe)
				require.NotNil(t, state.Params.OutputPipe)
			},
			BeginSplits: func(ctx context.Context, state PipeState[*int], in []flowz.SplitInfo, out []SplitConfig[*int]) (int, error) {
				beginSplitsCalls.Add(int32(len(in)))
				require.NotNil(t, state.Params.InputPipe)
				require.NotNil(t, state.Params.OutputPipe)
				for i := range out {
					count := 0
					out[i] = SplitConfig[*int]{
						State: &count,
					}
				}
				return len(out), nil
			},
			EmitElements: func(ctx context.Context, state SplitState[int, *int, *int], out []int) (int, error) {
				require.NotNil(t, state.InputSplit)
				require.NotNil(t, state.OutputSplit)
				require.NotNil(t, state.Pipe.Params.InputPipe)
				require.NotNil(t, state.Pipe.Params.OutputPipe)
				inBuf := make([]int, len(out))
				n, err := state.Fetch(ctx, inBuf, len(out))
				mult := *state.Pipe.State
				for i := 0; i < n; i++ {
					out[i] = inBuf[i] * mult
					*state.State++
				}
				return n, err
			},
			CloseSplit: func(ctx context.Context, state SplitState[int, *int, *int]) {
				closeSplitCalls.Add(1)
				require.NotNil(t, state.InputSplit)
				require.NotNil(t, state.OutputSplit)
			},
		}

		outPipe := New(src, opts)
		require.Equal(t, "test_transform_v2", outPipe.GetName())

		var results []int
		for {
			var splitBuf [4]flowz.Split[int]
			numSplits, rErr := outPipe.ReadSplits(ctx, splitBuf[:])
			for i := 0; i < numSplits; i++ {
				sp := splitBuf[i]
				for {
					var elemBuf [16]int
					n, err := sp.Read(ctx, elemBuf[:], len(elemBuf))
					if n > 0 {
						results = append(results, elemBuf[:n]...)
					}
					if err == io.EOF {
						break
					}
					require.NoError(t, err)
				}
				require.NoError(t, sp.Close())
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}

		if len(s.input) == 0 {
			require.Empty(t, results)
		} else {
			expected := make([]int, len(s.input))
			for i, v := range s.input {
				expected[i] = v * s.multiplier
			}
			require.Equal(t, expected, results)
		}
		require.Equal(t, int32(1), beginPipeCalls.Load())
		require.Equal(t, int32(1), closePipeCalls.Load())
		if len(s.input) > 0 {
			require.True(t, beginSplitsCalls.Load() > 0)
			require.True(t, closeSplitCalls.Load() > 0)
		}
	}

	t.Run("Scenario_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:       "Empty stream",
			input:      nil,
			splitSize:  10,
			multiplier: 2,
		})
	})

	t.Run("Scenario_SingleSplit", func(t *testing.T) {
		check(t, testScenario{
			name:       "Single split transformation",
			input:      []int{1, 2, 3, 4, 5},
			splitSize:  10,
			multiplier: 3,
		})
	})

	t.Run("Scenario_MultiSplit", func(t *testing.T) {
		check(t, testScenario{
			name:       "Multi split transformation",
			input:      []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
			splitSize:  3,
			multiplier: 10,
		})
	})
}

func TestUnitTransformV2EndSplit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5}, 5)

	opts := Options[int, int, struct{}, struct{}]{
		EmitElements: func(ctx context.Context, state SplitState[int, struct{}, struct{}], out []int) (int, error) {
			require.NotNil(t, state.InputSplit)
			require.NotNil(t, state.OutputSplit)
			inBuf := make([]int, len(out))
			n, err := state.Fetch(ctx, inBuf, len(out))
			for i := 0; i < n; i++ {
				out[i] = inBuf[i] * 2
			}
			return n, err
		},
		EndSplit: func(ctx context.Context, state SplitState[int, struct{}, struct{}], out []int) (int, error) {
			require.NotNil(t, state.InputSplit)
			require.NotNil(t, state.OutputSplit)
			if len(out) > 0 {
				out[0] = -999
				return 1, io.EOF
			}
			return 0, io.EOF
		},
	}

	outPipe := New(src, opts)

	var splitBuf [1]flowz.Split[int]
	n, err := outPipe.ReadSplits(ctx, splitBuf[:])
	require.NoError(t, err)
	require.Equal(t, 1, n)

	sp := splitBuf[0]
	defer sp.Close()

	var all []int
	var buf [10]int
	for {
		count, rErr := sp.Read(ctx, buf[:], len(buf))
		if count > 0 {
			all = append(all, buf[:count]...)
		}
		if rErr == io.EOF {
			break
		}
		require.NoError(t, rErr)
	}

	require.Equal(t, []int{2, 4, 6, 8, 10, -999}, all)
}

func TestUnitTransformV2PipeAndSplitConfig(t *testing.T) {
	type testScenario struct {
		name                  string
		splitTotalOverride    optionalz.Optional[int]
		splitsOrdered         bool
		elementsOrdered       bool
		elementTotalOverride  optionalz.Optional[int]
		wantSplitTotalKnown   bool
		wantElementTotalKnown bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]int{10, 20, 30}, 3)

		opts := Options[int, int, struct{}, struct{}]{
			BeginPipe: func(ctx context.Context, params PipeParams) (PipeConfig[struct{}], error) {
				return PipeConfig[struct{}]{
					SplitTotal:      s.splitTotalOverride,
					SplitsOrdered:   s.splitsOrdered,
					ElementsOrdered: s.elementsOrdered,
				}, nil
			},
			BeginSplits: func(ctx context.Context, state PipeState[struct{}], in []flowz.SplitInfo, out []SplitConfig[struct{}]) (int, error) {
				for i := range out {
					out[i] = SplitConfig[struct{}]{
						ElementTotal: s.elementTotalOverride,
					}
				}
				return len(out), nil
			},
			EmitElements: func(ctx context.Context, state SplitState[int, struct{}, struct{}], out []int) (int, error) {
				return state.Fetch(ctx, out, len(out))
			},
		}

		outPipe := New(src, opts)

		var splitBuf [1]flowz.Split[int]
		n, err := outPipe.ReadSplits(ctx, splitBuf[:])
		require.NoError(t, err)
		require.Equal(t, 1, n)

		sp := splitBuf[0]
		defer sp.Close()

		total, ok := outPipe.GetSplitTotal().Get()
		require.Equal(t, s.wantSplitTotalKnown, ok)
		if s.wantSplitTotalKnown {
			require.Equal(t, s.splitTotalOverride.Must(), total)
		}

		require.Equal(t, s.splitsOrdered, outPipe.IsSplitsOrdered())
		require.Equal(t, s.elementsOrdered, outPipe.IsElementsOrdered())
		require.Equal(t, s.elementsOrdered, sp.IsOrdered())

		elemCount, elemOk := sp.ElementTotal().Get()
		require.Equal(t, s.wantElementTotalKnown, elemOk)
		if s.wantElementTotalKnown {
			require.Equal(t, s.elementTotalOverride.Must(), elemCount)
		}
	}

	t.Run("Scenario_KnownTotalsAndOrdered", func(t *testing.T) {
		check(t, testScenario{
			name:                  "Known totals and true ordering",
			splitTotalOverride:    optionalz.Present(42),
			splitsOrdered:         true,
			elementsOrdered:       true,
			elementTotalOverride:  optionalz.Present(100),
			wantSplitTotalKnown:   true,
			wantElementTotalKnown: true,
		})
	})

	t.Run("Scenario_UnknownTotalsAndUnordered", func(t *testing.T) {
		check(t, testScenario{
			name:                  "Nil totals mean unknown and false ordering",
			splitTotalOverride:    optionalz.Empty[int](),
			splitsOrdered:         false,
			elementsOrdered:       false,
			elementTotalOverride:  optionalz.Empty[int](),
			wantSplitTotalKnown:   false,
			wantElementTotalKnown: false,
		})
	})
}

type trackSplit struct {
	flowz.Split[int]
	closed bool
}

func (ts *trackSplit) Close() error {
	ts.closed = true
	return nil
}

type singleSplitPipe struct {
	flowz.Pipe[int]
	split flowz.Split[int]
}

func (p *singleSplitPipe) ReadSplits(ctx context.Context, dst []flowz.Split[int]) (int, error) {
	if p.split != nil {
		dst[0] = p.split
		p.split = nil
		return 1, nil
	}
	return 0, io.EOF
}

func TestUnitTransformDeferzCleanupOnBeginSplitsError(t *testing.T) {
	ctx := context.Background()
	rawSp := flowz.NewSliceSplit([]int{1, 2, 3}, true)
	ts := &trackSplit{Split: rawSp}
	p := &singleSplitPipe{split: ts}

	outPipe := New(p, Options[int, int, struct{}, struct{}]{
		BeginSplits: func(ctx context.Context, state PipeState[struct{}], in []flowz.SplitInfo, out []SplitConfig[struct{}]) (int, error) {
			return 0, io.ErrUnexpectedEOF
		},
	})

	var splitBuf [1]flowz.Split[int]
	_, err := outPipe.ReadSplits(ctx, splitBuf[:])
	require.Error(t, err)
	require.True(t, ts.closed, "deferz must close inSplits when BeginSplits returns an error")
}

func TestUnitTransformMetrics(t *testing.T) {
	ctx := context.Background()
	src := sliceflowz.NewPipe([]int{1, 2, 3}, 3)

	pipe := New(src, Options[int, int, any, any]{
		EmitElements: func(ctx context.Context, state SplitState[int, any, any], out []int) (int, error) {
			inBuf := make([]int, len(out))
			n, err := state.Fetch(ctx, inBuf, len(out))
			for i := 0; i < n; i++ {
				out[i] = inBuf[i] * 2
			}
			return n, err
		},
		Metrics: func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot {
			val := int64(100)
			snap.TotalWork = &val
			return snap
		},
	})

	var splits [1]flowz.Split[int]
	n, err := pipe.ReadSplits(ctx, splits[:])
	require.NoError(t, err)
	require.Equal(t, 1, n)

	buf := make([]int, 5)
	nr, err := splits[0].Read(ctx, buf, len(buf))
	require.NoError(t, err)
	require.Equal(t, 3, nr)

	nrEOF, errEOF := splits[0].Read(ctx, buf, len(buf))
	require.Equal(t, io.EOF, errEOF)
	require.Equal(t, 0, nrEOF)

	snap := pipe.GetMetrics()
	require.Equal(t, int64(3), snap.ElementsIn)
	require.Equal(t, int64(3), snap.ElementsOut)
	require.NotNil(t, snap.TotalWork)
	require.Equal(t, int64(100), *snap.TotalWork)
	require.NotNil(t, snap.TotalElements)
	require.Equal(t, int64(3), *snap.TotalElements)
	require.Len(t, snap.Pipes, 1)
}
