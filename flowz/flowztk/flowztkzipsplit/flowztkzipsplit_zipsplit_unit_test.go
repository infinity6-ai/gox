package flowztkzipsplit_test

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	. "github.com/infinity6-ai/gox/flowz/flowztk/flowztkzipsplit"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitZipSplit(t *testing.T) {
	type testScenario struct {
		name          string
		input1        []int
		splits1       int
		input2        []int
		splits2       int
		opts          Options[int, string]
		expectedReady int
		expected      []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		p1 := sliceflowz.NewPipe(s.input1, len(s.input1)/s.splits1)
		p2 := sliceflowz.NewPipe(s.input2, len(s.input2)/s.splits2)

		zipped := New([]flowz.Pipe[int]{p1, p2}, s.opts)

		require.Equal(t, s.expectedReady, zipped.IsReadyNewSplits())

		collector := flowztkcollect.New(zipped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expected, collector.Items())
	}

	t.Run("basic_equal_length", func(t *testing.T) {
		check(t, testScenario{
			name:    "basic_equal_length",
			input1:  []int{1, 2, 3},
			splits1: 1,
			input2:  []int{10, 20, 30},
			splits2: 1,
			opts: Options[int, string]{
				Element: func(ctx context.Context, elements []*int) (string, error) {
					var v1, v2 string
					if elements[0] != nil {
						v1 = fmt.Sprintf("%d", *elements[0])
					} else {
						v1 = "nil"
					}
					if elements[1] != nil {
						v2 = fmt.Sprintf("%d", *elements[1])
					} else {
						v2 = "nil"
					}
					return v1 + "-" + v2, nil
				},
			},
			expectedReady: 1,
			expected:      []string{"1-10", "2-20", "3-30"},
		})
	})

	t.Run("unequal_split_counts_padded", func(t *testing.T) {
		// Pipe A has 1 split of 2 items
		// Pipe B has 2 splits of 2 items
		// Output should pad Pipe A with nil splits, up to the max split total (2).
		check(t, testScenario{
			name:    "unequal_split_counts_padded",
			input1:  []int{1, 2},
			splits1: 1,
			input2:  []int{10, 20, 30, 40},
			splits2: 2,
			opts: Options[int, string]{
				Element: func(ctx context.Context, elements []*int) (string, error) {
					var v1, v2 string
					if elements[0] != nil {
						v1 = fmt.Sprintf("%d", *elements[0])
					} else {
						v1 = "nil"
					}
					if elements[1] != nil {
						v2 = fmt.Sprintf("%d", *elements[1])
					} else {
						v2 = "nil"
					}
					return v1 + "-" + v2, nil
				},
			},
			expectedReady: 1,
			expected: []string{
				"1-10", "2-20",       // First paired split
				"nil-30", "nil-40",   // Second paired split (A is nil)
			},
		})
	})

	t.Run("unequal_element_counts_padded", func(t *testing.T) {
		// Pipe A has 1 split of 2 items
		// Pipe B has 1 split of 4 items
		// Output split should pad Pipe A with nil elements up to max element total (4).
		check(t, testScenario{
			name:    "unequal_element_counts_padded",
			input1:  []int{1, 2},
			splits1: 1,
			input2:  []int{10, 20, 30, 40},
			splits2: 1,
			opts: Options[int, string]{
				Element: func(ctx context.Context, elements []*int) (string, error) {
					var v1, v2 string
					if elements[0] != nil {
						v1 = fmt.Sprintf("%d", *elements[0])
					} else {
						v1 = "nil"
					}
					if elements[1] != nil {
						v2 = fmt.Sprintf("%d", *elements[1])
					} else {
						v2 = "nil"
					}
					return v1 + "-" + v2, nil
				},
			},
			expectedReady: 1,
			expected: []string{
				"1-10", "2-20", "nil-30", "nil-40",
			},
		})
	})

	t.Run("truncate_splits", func(t *testing.T) {
		check(t, testScenario{
			name:    "truncate_splits",
			input1:  []int{1, 2, 3, 4},
			splits1: 2,
			input2:  []int{10, 20, 30, 40},
			splits2: 2,
			opts: Options[int, string]{
				BeginPipe: func(pipeInfos []flowz.PipeInfo, cfg *PipeConfig) error {
					cfg.SplitTotal = optionalz.Present(1) // Force stop after 1 split
					return nil
				},
				Element: func(ctx context.Context, elements []*int) (string, error) {
					return fmt.Sprintf("%d-%d", *elements[0], *elements[1]), nil
				},
			},
			expectedReady: 1,
			expected: []string{
				"1-10", "2-20",
			},
		})
	})

	t.Run("truncate_elements", func(t *testing.T) {
		check(t, testScenario{
			name:    "truncate_elements",
			input1:  []int{1, 2, 3, 4},
			splits1: 1,
			input2:  []int{10, 20, 30, 40},
			splits2: 1,
			opts: Options[int, string]{
				BeginSplit: func(ctx context.Context, splitInfos []flowz.SplitInfo, cfg *SplitConfig) error {
					cfg.ElementTotal = optionalz.Present(2) // Force stop after 2 items
					return nil
				},
				Element: func(ctx context.Context, elements []*int) (string, error) {
					return fmt.Sprintf("%d-%d", *elements[0], *elements[1]), nil
				},
			},
			expectedReady: 1,
			expected: []string{
				"1-10", "2-20",
			},
		})
	})

	t.Run("end_split_trailing", func(t *testing.T) {
		check(t, testScenario{
			name:    "end_split_trailing",
			input1:  []int{1, 2},
			splits1: 1,
			input2:  []int{10, 20},
			splits2: 1,
			opts: Options[int, string]{
				Element: func(ctx context.Context, elements []*int) (string, error) {
					return fmt.Sprintf("%d", *elements[0]), nil
				},
				EndSplit: func(ctx context.Context, splitInfos []flowz.SplitInfo) ([]string, error) {
					return []string{"trailing1", "trailing2"}, nil
				},
			},
			expectedReady: 1,
			expected: []string{
				"1", "2", "trailing1", "trailing2",
			},
		})
	})
}

func TestUnitZipSplitLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	p1 := sliceflowz.NewPipe([]int{1, 2}, 2)
	p2 := sliceflowz.NewPipe([]int{10, 20}, 2)

	var beginPipeCalled, beginSplitCalled, closeSplitCalled, endPipeCalled, closePipeCalled bool

	zipped := New([]flowz.Pipe[int]{p1, p2}, Options[int, string]{
		BeginPipe: func(pipeInfos []flowz.PipeInfo, cfg *PipeConfig) error {
			beginPipeCalled = true
			return nil
		},
		BeginSplit: func(ctx context.Context, splitInfos []flowz.SplitInfo, cfg *SplitConfig) error {
			beginSplitCalled = true
			return nil
		},
		Element: func(ctx context.Context, elements []*int) (string, error) {
			return fmt.Sprintf("%d", *elements[0]), nil
		},
		CloseSplit: func(splitInfos []flowz.SplitInfo) {
			closeSplitCalled = true
		},
		EndPipe: func(ctx context.Context, pipeInfos []flowz.PipeInfo) error {
			endPipeCalled = true
			return nil
		},
		ClosePipe: func(pipeInfos []flowz.PipeInfo) {
			closePipeCalled = true
		},
	})

	var splits [1]flowz.Split[string]
	n, err := zipped.ReadSplits(ctx, splits[:])
	require.NoError(t, err)
	require.Equal(t, 1, n)

	sp := splits[0]
	var elems [4]string
	en, err := sp.Read(ctx, elems[:], 4)
	require.NoError(t, err)
	require.Equal(t, 2, en)
	require.Equal(t, "1", elems[0])
	require.Equal(t, "2", elems[1])

	// Read again to hit EOF on split
	en2, err2 := sp.Read(ctx, elems[:], 4)
	require.Equal(t, io.EOF, err2)
	require.Equal(t, 0, en2)

	require.NoError(t, sp.Close())

	// Read again to hit EOF on pipe
	n, err = zipped.ReadSplits(ctx, splits[:])
	require.Equal(t, io.EOF, err)
	require.Equal(t, 0, n)

	require.True(t, beginPipeCalled)
	require.True(t, beginSplitCalled)
	require.True(t, closeSplitCalled)
	require.True(t, endPipeCalled)
	require.True(t, closePipeCalled)
}

type trackCloserSplit struct {
	flowz.Split[int]
	closed bool
}

func (t *trackCloserSplit) Close() error {
	t.closed = true
	return t.Split.Close()
}

type trackCloserPipe struct {
	flowz.Pipe[int]
	rawSplit *trackCloserSplit
}

func (p *trackCloserPipe) ReadSplits(ctx context.Context, dst []flowz.Split[int]) (int, error) {
	if p.rawSplit != nil {
		dst[0] = p.rawSplit
		p.rawSplit = nil
		return 1, nil
	}
	return 0, io.EOF
}

func TestUnitZipSplitDeferzCleanupOnBeginSplitError(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rawSp1 := &trackCloserSplit{Split: flowz.NewSliceSplit([]int{1, 2}, true)}
	rawSp2 := &trackCloserSplit{Split: flowz.NewSliceSplit([]int{3, 4}, true)}

	p1 := &trackCloserPipe{Pipe: sliceflowz.NewPipe([]int{1, 2}, 2), rawSplit: rawSp1}
	p2 := &trackCloserPipe{Pipe: sliceflowz.NewPipe([]int{3, 4}, 2), rawSplit: rawSp2}

	zipped := New([]flowz.Pipe[int]{p1, p2}, Options[int, string]{
		BeginSplit: func(ctx context.Context, splitInfos []flowz.SplitInfo, cfg *SplitConfig) error {
			return fmt.Errorf("simulated begin split failure")
		},
		Element: func(ctx context.Context, elements []*int) (string, error) {
			return "", nil
		},
	})

	var dst [1]flowz.Split[string]
	_, err := zipped.ReadSplits(ctx, dst[:])
	require.Error(t, err)

	require.True(t, rawSp1.closed, "deferz must close input split 1 when BeginSplit returns error")
	require.True(t, rawSp2.closed, "deferz must close input split 2 when BeginSplit returns error")
}
