package cluster_test

import . "github.com/infinity6-ai/gox/flowz/cluster"

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcluster"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/registry"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func teardown() {
	registry.Reset()
}

func TestUnitClusterFraming(t *testing.T) {
	type testScenario struct {
		name     string
		payloads [][]byte
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var buf bytes.Buffer

		for _, p := range s.payloads {
			err := WriteFrame(&buf, p)
			require.NoError(t, err)
		}

		var readBack [][]byte
		for {
			data, err := ReadFrame(&buf)
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			readBack = append(readBack, data)
		}

		require.Equal(t, s.payloads, readBack)
	}

	t.Run("writes and reads varied byte frames", func(t *testing.T) {
		check(t, testScenario{
			name: "writes and reads varied byte frames",
			payloads: [][]byte{
				[]byte("hello"),
				[]byte(""),
				[]byte("streaming http/2 chunked framing"),
				bytes.Repeat([]byte{0x42}, 1024),
			},
		})
	})
}

func TestUnitClusterStreamingHTTP2(t *testing.T) {
	type testScenario struct {
		name        string
		taskName    string
		inputs      []int
		batchSize   int
		expectedOut []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		// 1. Register task in registry
		registry.RegisterTask(s.taskName, func(in flowz.Pipe[int]) flowz.Pipe[string] {
			return flowztkmap.Map(in, func(x int) string {
				return fmt.Sprintf("val:%d", x*x)
			})
		})

		// 2. Start HTTP/2 worker server using httptest
		handler := NewWorkerHandler(WorkerOptions{})
		ts := httptest.NewUnstartedServer(handler)
		ts.EnableHTTP2 = true
		ts.StartTLS()
		defer ts.Close()

		// 3. Create input pipe with batches of splits
		inPipe := sliceflowz.NewPipe(s.inputs, s.batchSize)

		// 4. Create ClusterTask pointing to test worker
		clusterTask := flowztkcluster.NewTask[int, string](s.taskName, inPipe, flowztkcluster.TaskOptions{
			WorkerURL:      ts.URL,
			HTTPClient:     ts.Client(),
			MaxConcurrency: 4,
		})

		// 5. Connect collector to ClusterTask.OutPipe()
		collector := flowztkcollect.New(clusterTask.OutPipe())

		// 6. Execute via scheduler
		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 4,
		})
		sched.Register(clusterTask, collector)

		err := sched.Run(context.Background())
		require.NoError(t, err)

		results := collector.Items()
		require.ElementsMatch(t, s.expectedOut, results)
	}

	t.Run("streams 20 items in splits of 5 across HTTP/2 worker server", func(t *testing.T) {
		items := make([]int, 20)
		expected := make([]string, 20)
		for i := 0; i < 20; i++ {
			items[i] = i + 1
			expected[i] = fmt.Sprintf("val:%d", (i+1)*(i+1))
		}

		check(t, testScenario{
			name:        "streams 20 items in splits of 5 across HTTP/2 worker server",
			taskName:    "square_task",
			inputs:      items,
			batchSize:   5,
			expectedOut: expected,
		})
	})
}

func TestUnitClusterErrors(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		handler := NewWorkerHandler(WorkerOptions{})
		ts := httptest.NewUnstartedServer(handler)
		ts.EnableHTTP2 = true
		ts.StartTLS()
		defer ts.Close()

		// Requesting unregistered task returns HTTP 404
		inPipe := sliceflowz.NewPipe([]int{1, 2, 3}, 2)
		clusterTask := flowztkcluster.NewTask[int, int]("unknown_task", inPipe, flowztkcluster.TaskOptions{
			WorkerURL:  ts.URL,
			HTTPClient: ts.Client(),
		})

		err := clusterTask.RunOne(context.Background())
		require.Error(t, err)
		require.Contains(t, err.Error(), "404")

		// Context cancellation aborts request
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		inPipe2 := sliceflowz.NewPipe([]int{1}, 1)
		clusterTask2 := flowztkcluster.NewTask[int, int]("unknown_task", inPipe2, flowztkcluster.TaskOptions{
			WorkerURL:  ts.URL,
			HTTPClient: ts.Client(),
		})
		err = clusterTask2.RunOne(ctx)
		require.Error(t, err)
	}

	t.Run("descriptive errors on missing tasks and context cancellation", func(t *testing.T) {
		check(t, testScenario{
			name: "descriptive errors on missing tasks and context cancellation",
		})
	})
}
