package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitConcurrency(t *testing.T) {
	type testScenario struct {
		name           string
		concurrency    Concurrency
		minVal         int
		maxVal         int
		expectedIsNull bool
		expectedGet    int
		expectedString string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		require.Equal(t, s.expectedIsNull, s.concurrency.IsNull())
		require.Equal(t, s.expectedGet, s.concurrency.Get(s.minVal, s.maxVal))
		require.Equal(t, s.expectedString, s.concurrency.String())
	}

	t.Run("Scenario_Zero_Unconstrained", func(t *testing.T) {
		check(t, testScenario{
			name:           "zero is unconstrained and yields maxVal",
			concurrency:    0,
			minVal:         1,
			maxVal:         28,
			expectedIsNull: true,
			expectedGet:    28,
			expectedString: "unconstrained",
		})
	})

	t.Run("Scenario_Negative_Unconstrained", func(t *testing.T) {
		check(t, testScenario{
			name:           "negative is unconstrained and yields maxVal",
			concurrency:    -1,
			minVal:         1,
			maxVal:         16,
			expectedIsNull: true,
			expectedGet:    16,
			expectedString: "unconstrained",
		})
	})

	t.Run("Scenario_Positive_Constrained_Below_Max", func(t *testing.T) {
		check(t, testScenario{
			name:           "positive below maxVal clamps to concurrency",
			concurrency:    4,
			minVal:         1,
			maxVal:         28,
			expectedIsNull: false,
			expectedGet:    4,
			expectedString: "4",
		})
	})

	t.Run("Scenario_Positive_Constrained_Above_Max", func(t *testing.T) {
		check(t, testScenario{
			name:           "positive above maxVal clamps to maxVal",
			concurrency:    10,
			minVal:         1,
			maxVal:         3,
			expectedIsNull: false,
			expectedGet:    3,
			expectedString: "10",
		})
	})

	t.Run("Scenario_Zero_MaxVal", func(t *testing.T) {
		check(t, testScenario{
			name:           "maxVal <= 0 returns 0",
			concurrency:    4,
			minVal:         1,
			maxVal:         0,
			expectedIsNull: false,
			expectedGet:    0,
			expectedString: "4",
		})
	})

	t.Run("Scenario_Respects_MinVal", func(t *testing.T) {
		check(t, testScenario{
			name:           "clamps to minVal if concurrency is lower than minVal",
			concurrency:    1,
			minVal:         2,
			maxVal:         5,
			expectedIsNull: false,
			expectedGet:    2,
			expectedString: "1",
		})
	})
}
