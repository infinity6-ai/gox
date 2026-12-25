package registry_test

import . "github.com/infinity6-ai/gox/flowz/registry"

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/stretchr/testify/require"
)

func teardown() {
	Reset()
}

func TestUnitRegistryLifecycle(t *testing.T) {
	type testScenario struct {
		name        string
		taskName    string
		desc        string
		inputItems  []string
		expectedOut []int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		// 1. Register task with options
		RegisterTaskWithOptions(s.taskName, func(in flowz.Pipe[string]) flowz.Pipe[int] {
			return flowztkmap.Map(in, func(val string) int {
				return len(val)
			})
		}, Options{
			Description: s.desc,
		})

		// 2. HasTask and ListTasks
		require.True(t, HasTask(s.taskName))
		require.Contains(t, ListTasks(), strings.ToLower(s.taskName))

		// 3. GetDescriptor
		desc, err := GetDescriptor(s.taskName)
		require.NoError(t, err)
		require.Equal(t, strings.ToLower(s.taskName), desc.Name)
		require.Equal(t, s.desc, desc.Description)
		require.Equal(t, reflect.TypeOf(""), desc.InType)
		require.Equal(t, reflect.TypeOf(int(0)), desc.OutType)

		// 4. GetTask and execute
		factory, err := GetTask[string, int](s.taskName)
		require.NoError(t, err)

		inPipe := sliceflowz.NewPipe(s.inputItems, 2)
		outPipe := factory(inPipe)

		collector := flowztkcollect.New(outPipe)
		err = collector.RunOne(context.Background())
		for err == nil {
			err = collector.RunOne(context.Background())
		}
		require.Equal(t, io.EOF, err)
		require.Equal(t, s.expectedOut, collector.Items())

		// 5. MustGetTask
		mustFactory := MustGetTask[string, int](s.taskName)
		require.NotNil(t, mustFactory)

		// 6. Dynamic Invoke
		invInPipe := sliceflowz.NewPipe(s.inputItems, 2)
		invOutAny, err := Invoke(s.taskName, invInPipe)
		require.NoError(t, err)
		invOutPipe, ok := invOutAny.(flowz.Pipe[int])
		require.True(t, ok)

		invCollector := flowztkcollect.New(invOutPipe)
		for invCollector.RunOne(context.Background()) == nil {
		}
		require.Equal(t, s.expectedOut, invCollector.Items())

		// 7. Unregister
		require.True(t, Unregister(s.taskName))
		require.False(t, HasTask(s.taskName))
		require.False(t, Unregister(s.taskName))
	}

	t.Run("Register, inspect, invoke and unregister string-to-int length task", func(t *testing.T) {
		check(t, testScenario{
			name:        "Register, inspect, invoke and unregister string-to-int length task",
			taskName:    "string_length",
			desc:        "Computes the byte length of string inputs",
			inputItems:  []string{"go", "pipeline", "distributed"},
			expectedOut: []int{2, 8, 11},
		})
	})
}

func TestUnitRegistryTypeMismatch(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		RegisterTask("int_to_string", func(in flowz.Pipe[int]) flowz.Pipe[string] {
			return flowztkmap.Map(in, func(x int) string { return "num" })
		})

		// Type mismatch on GetTask: requesting float64 -> string instead of int -> string
		_, err := GetTask[float64, string]("int_to_string")
		require.Error(t, err)
		require.Contains(t, err.Error(), "registered with (int -> string), but requested with (float64 -> string)")

		// Type mismatch on Invoke: passing flowz.Pipe[string] instead of flowz.Pipe[int]
		strPipe := sliceflowz.NewPipe([]string{"hello"}, 1)
		_, err = Invoke("int_to_string", strPipe)
		require.Error(t, err)
		require.Contains(t, err.Error(), "expected input int")
	}

	t.Run("Type mismatch returns descriptive errors on GetTask and Invoke", func(t *testing.T) {
		check(t, testScenario{
			name: "Type mismatch returns descriptive errors on GetTask and Invoke",
		})
	})
}

func TestUnitRegistryErrorsAndPanics(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		// 1. Empty name panic
		require.Panics(t, func() {
			RegisterTask("", func(in flowz.Pipe[int]) flowz.Pipe[int] { return in })
		})

		// 2. Nil factory panic
		require.Panics(t, func() {
			RegisterTask[int, int]("nil_factory", nil)
		})

		// 3. Duplicate registration panic
		RegisterTask("unique_task", func(in flowz.Pipe[int]) flowz.Pipe[int] { return in })
		require.Panics(t, func() {
			RegisterTask("unique_task", func(in flowz.Pipe[int]) flowz.Pipe[int] { return in })
		})

		// 4. Task not found errors
		_, err := GetTask[int, int]("non_existent")
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")

		require.Panics(t, func() {
			MustGetTask[int, int]("non_existent")
		})

		_, err = GetDescriptor("non_existent")
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")

		_, err = Invoke("non_existent", nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")
	}

	t.Run("Panics on invalid registrations and errors on unknown tasks", func(t *testing.T) {
		check(t, testScenario{
			name: "Panics on invalid registrations and errors on unknown tasks",
		})
	})
}
