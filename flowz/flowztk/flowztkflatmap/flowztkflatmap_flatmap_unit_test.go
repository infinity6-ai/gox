package flowztkflatmap_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkflatmap"

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitFlatMapTransform(t *testing.T) {
	type testScenario struct {
		name          string
		input         []string
		batchSize     int
		expectedWords []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		src := sliceflowz.NewPipe(s.input, s.batchSize)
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
				dst := make([]string, s.batchSize*4)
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

	t.Run("flattens_sentences_into_words_across_splits", func(t *testing.T) {
		input := make([]string, 20)
		var expected []string
		for i := range input {
			input[i] = fmt.Sprintf("word%d_a word%d_b", i, i)
			expected = append(expected, fmt.Sprintf("word%d_a", i), fmt.Sprintf("word%d_b", i))
		}

		check(t, testScenario{
			name:          "20 lines into 40 words",
			input:         input,
			batchSize:     5,
			expectedWords: expected,
		})
	})
}

func TestUnitFlatMapSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe([]string{"hello world", "foo bar baz"}, 1)
		flatMapped := FlatMap(src, func(s string) []string {
			return strings.Fields(s)
		})

		collector := flowztkcollect.New(flatMapped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, []string{"hello", "world", "foo", "bar", "baz"}, collector.Items())

		snap := flatMapped.GetMetrics()
		require.Equal(t, int64(2), snap.ElementsIn)
		require.Equal(t, int64(5), snap.ElementsOut)
		require.NotNil(t, snap.TotalElements)
		require.Equal(t, int64(2), *snap.TotalElements)
		require.Len(t, snap.Pipes, 1)
	}

	t.Run("flatmap_integrates_with_scheduler", func(t *testing.T) {
		check(t, testScenario{name: "flatmap_integrates_with_scheduler"})
	})
}
