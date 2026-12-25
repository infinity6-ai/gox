package flowztkflatmap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkflatmap"

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitFlatMapTransform(t *testing.T) {
	type testScenario struct {
		name          string
		lines         []string
		expectedWords []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.lines, 2)
		flatMapped := FlatMap(src, func(line string) []string {
			return strings.Fields(line)
		})

		readyAware, ok := flatMapped.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)
		require.False(t, readyAware.IsFull())

		var allWords []string
		splitBuf := make([]flowz.Split[string], 2)

		for {
			n, err := flatMapped.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			require.NoError(t, err)

			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]string, 10)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						allWords = append(allWords, dst[:readN]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				require.NoError(t, sp.Close())
			}
		}

		require.Equal(t, s.expectedWords, allWords)
	}

	t.Run("flattens_strings_into_tokens", func(t *testing.T) {
		check(t, testScenario{
			name: "tokenizing text lines",
			lines: []string{
				"hello world",
				"flowz reactive streaming",
				"fast zero allocation",
			},
			expectedWords: []string{
				"hello", "world",
				"flowz", "reactive", "streaming",
				"fast", "zero", "allocation",
			},
		})
	})
}

func TestUnitFlatMapSplit(t *testing.T) {
	type testScenario struct {
		name     string
		input    []string
		expected []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		rawSplit := sliceflowz.NewSplit(s.input, true)
		flatSplit := Split(rawSplit, func(s string) []string {
			return strings.Split(s, ",")
		})
		defer func() {
			require.NoError(t, flatSplit.Close())
		}()

		buf := make([]string, 2)
		var results []string
		for {
			n, err := flatSplit.Read(ctx, buf, len(buf))
			if n > 0 {
				results = append(results, buf[:n]...)
			}
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		require.Equal(t, s.expected, results)
	}

	t.Run("flattens_split_elements_directly", func(t *testing.T) {
		check(t, testScenario{
			name:     "split comma-separated tokens",
			input:    []string{"a,b", "c,d,e"},
			expected: []string{"a", "b", "c", "d", "e"},
		})
	})
}

func TestUnitFlatMapSplitPeekDiscard(t *testing.T) {
	ctx := context.Background()
	rawSplit := flowz.NewSliceSplit([]string{"a,b", "c,d"}, true)
	fmSplit := Split(rawSplit, func(s string) []string {
		var out []string
		for _, part := range []rune(s) {
			if part != ',' {
				out = append(out, string(part))
			}
		}
		return out
	})
	defer func() { require.NoError(t, fmSplit.Close()) }()

	buf := make([]string, 2)
	n, err := fmSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []string{"a", "b"}, buf[:n])

	discarded, dErr := fmSplit.Read(ctx, nil, 1)
	require.NoError(t, dErr)
	require.Equal(t, 1, discarded)

	n, err = fmSplit.Peek(ctx, buf)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	require.Equal(t, []string{"b", "c"}, buf[:n])
}
