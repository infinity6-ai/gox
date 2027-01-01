package mockstate_test

import . "github.com/infinity6-ai/gox/flowz/internal/mockstate"

import (
	"testing"

	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitMockState(t *testing.T) {
	type testScenario struct {
		name           string
		opts           Options
		newStatus      task.Status
		newRoutines    int
		expectedStatus task.Status
		expectedRout   int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		m := New(s.opts)
		require.Equal(t, s.opts.Status, m.Status())
		require.Equal(t, s.opts.ActiveRoutines, m.ActiveRoutines())

		m.SetStatus(s.newStatus)
		require.Equal(t, s.expectedStatus, m.Status())

		m.SetActiveRoutines(s.newRoutines)
		require.Equal(t, s.expectedRout, m.ActiveRoutines())
	}

	t.Run("Scenario_Default_Options", func(t *testing.T) {
		check(t, testScenario{
			name:           "default options update lifecycle",
			opts:           Options{Status: task.StatusReady, ActiveRoutines: 0},
			newStatus:      task.StatusRunning,
			newRoutines:    2,
			expectedStatus: task.StatusRunning,
			expectedRout:   2,
		})
	})

	t.Run("Scenario_Running_To_Finalized", func(t *testing.T) {
		check(t, testScenario{
			name:           "running to finalized transition",
			opts:           Options{Status: task.StatusRunning, ActiveRoutines: 4},
			newStatus:      task.StatusFinalized,
			newRoutines:    0,
			expectedStatus: task.StatusFinalized,
			expectedRout:   0,
		})
	})
}
