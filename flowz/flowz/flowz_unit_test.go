package flowz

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
