package flowztkio_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkio"

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitLineScanner(t *testing.T) {
	type testScenario struct {
		name          string
		input         string
		batchSize     int
		expectedLines []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		reader := strings.NewReader(s.input)
		task, pipe := FromLines(reader, LineOptions{BatchSize: s.batchSize})
		collector := flowztkcollect.New(pipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 2,
		})
		sched.Register(task, collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expectedLines, collector.Items())
	}

	t.Run("Scenario_Empty_Input", func(t *testing.T) {
		check(t, testScenario{
			name:          "empty input",
			input:         "",
			batchSize:     5,
			expectedLines: []string{},
		})
	})

	t.Run("Scenario_Single_Line", func(t *testing.T) {
		check(t, testScenario{
			name:          "single line without trailing newline",
			input:         "hello world",
			batchSize:     5,
			expectedLines: []string{"hello world"},
		})
	})

	t.Run("Scenario_Multiple_Lines_Batching", func(t *testing.T) {
		check(t, testScenario{
			name:          "multiple lines split across batches",
			input:         "line 1\nline 2\nline 3\nline 4\nline 5",
			batchSize:     2,
			expectedLines: []string{"line 1", "line 2", "line 3", "line 4", "line 5"},
		})
	})
}

func TestUnitLinesPull(t *testing.T) {
	type testScenario struct {
		name          string
		input         string
		batchSize     int
		expectedLines []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		reader := strings.NewReader(s.input)
		pipe := Lines(reader, s.batchSize)
		collector := flowztkcollect.New(pipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 2,
		})
		// Notice: Only collector is registered, no producer task!
		sched.Register(collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		require.Equal(t, s.expectedLines, collector.Items())
	}

	t.Run("Scenario_Lines_Pull_Stream", func(t *testing.T) {
		check(t, testScenario{
			name:          "pull stream lines without task",
			input:         "apple\nbanana\ncherry\ndate",
			batchSize:     2,
			expectedLines: []string{"apple", "banana", "cherry", "date"},
		})
	})

	t.Run("Scenario_Lines_Pull_Empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "pull stream empty",
			input:         "",
			batchSize:     2,
			expectedLines: []string{},
		})
	})
}
