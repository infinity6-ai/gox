package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitPartialHandledError(t *testing.T) {
	type testScenario struct {
		name          string
		inputError    PartialHandledError
		expectedMsg   string
		expectedCause error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		require.Equal(t, s.expectedMsg, s.inputError.Error())
		require.Equal(t, s.expectedCause, s.inputError.Unwrap())
	}

	rootErr := errors.New("deadline exceeded")

	t.Run("formats_handled_count_and_root_cause", func(t *testing.T) {
		check(t, testScenario{
			name: "Partial failure after 42 elements",
			inputError: PartialHandledError{
				HandledCount: 42,
				Err:          rootErr,
			},
			expectedMsg:   "flowz: partially handled 42 elements before error: deadline exceeded",
			expectedCause: rootErr,
		})
	})
}

func TestUnitPipeAndSplitInfo(t *testing.T) {
	type testScenario struct {
		name                 string
		splitItems           []string
		splitOrdered         bool
		pipeName             string
		expectedSplitLen     int
		expectedSplitOrdered bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		sp := NewSliceSplit(s.splitItems, s.splitOrdered)
		var spInfo SplitInfo = sp
		l, ok := spInfo.ElementTotal().Get()
		require.True(t, ok)
		require.Equal(t, s.expectedSplitLen, l)
		require.Equal(t, s.expectedSplitOrdered, spInfo.IsOrdered())

		pw := NewPipe[string](BufferOptions{Name: s.pipeName})
		pipe := pw.GetPipe()
		var pInfo PipeInfo = pipe
		require.Equal(t, s.pipeName, pInfo.GetName())
		require.True(t, pInfo.IsSplitsOrdered())
		require.False(t, pInfo.IsSplitsStatic())
		require.True(t, pInfo.IsElementsOrdered())
	}

	t.Run("Scenario_OrderedMetadata", func(t *testing.T) {
		check(t, testScenario{
			name:                 "ordered slice split and pipe info inspection",
			splitItems:           []string{"a", "b", "c"},
			splitOrdered:         true,
			pipeName:             "test-pipe",
			expectedSplitLen:     3,
			expectedSplitOrdered: true,
		})
	})

	t.Run("Scenario_UnorderedMetadata", func(t *testing.T) {
		check(t, testScenario{
			name:                 "unordered slice split metadata inspection",
			splitItems:           []string{"x"},
			splitOrdered:         false,
			pipeName:             "unordered-pipe",
			expectedSplitLen:     1,
			expectedSplitOrdered: false,
		})
	})
}
