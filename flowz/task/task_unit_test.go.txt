package task_test

import . "github.com/infinity6-ai/gox/flowz/task"

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/stretchr/testify/require"
)

func TestUnitTaskInterface(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		writer := flowz.NewPipe[int](flowz.BufferOptions{MaxBytes: 1024})
		reader := writer.GetPipe()

		taskInstance := NewTask(reader, func(ctx context.Context, split flowz.Split[int]) error {
			return nil
		})

		require.NotNil(t, taskInstance)
		require.Equal(t, 0, taskInstance.RoutineDemand(context.Background()))

		base := &Base{}
		require.Equal(t, 0, base.ActiveRoutines())
		require.Equal(t, StatusNone, base.Status())
		require.Equal(t, "NONE", StatusNone.String())
		require.Equal(t, "READY", StatusReady.String())
		require.Equal(t, "STARTING", StatusStarting.String())
		require.Equal(t, "RUNNING", StatusRunning.String())
		require.Equal(t, "FINALIZING", StatusFinalizing.String())
		require.Equal(t, "FINALIZED", StatusFinalized.String())
		require.Equal(t, "UNKNOWN", Status(999).String())
	}

	t.Run("NewTask_creates_valid_Task_implementation", func(t *testing.T) {
		check(t, testScenario{
			name: "NewTask creation",
		})
	})
}

func TestUnitTaskName(t *testing.T) {
	type testScenario struct {
		name         string
		configured   string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		b := &Base{}
		if s.configured != "" {
			b.SetName(s.configured)
		}
		require.Equal(t, s.expectedName, b.Name())
	}

	t.Run("defaults_to_task_when_unset", func(t *testing.T) {
		check(t, testScenario{
			name:         "Default task name",
			configured:   "",
			expectedName: "task",
		})
	})

	t.Run("returns_configured_name_when_set", func(t *testing.T) {
		check(t, testScenario{
			name:         "Configured task name",
			configured:   "custom_worker",
			expectedName: "custom_worker",
		})
	})
}
