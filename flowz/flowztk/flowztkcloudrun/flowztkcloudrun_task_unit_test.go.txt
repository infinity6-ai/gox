package flowztkcloudrun_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkcloudrun"

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/cluster"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/registry"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitCloudRunAlias(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer registry.Reset()

		registry.RegisterTask("cloudrun_task", func(in flowz.Pipe[string]) flowz.Pipe[string] {
			return flowztkmap.Map(in, func(s string) string { return "cr:" + s })
		})

		handler := cluster.NewWorkerHandler(cluster.WorkerOptions{})
		ts := httptest.NewUnstartedServer(handler)
		ts.EnableHTTP2 = true
		ts.StartTLS()
		defer ts.Close()

		inPipe := sliceflowz.NewPipe([]string{"img1", "img2"}, 1)

		// Instantiate via flowztkcloudrun.NewTask
		crTask := NewTask[string, string]("cloudrun_task", inPipe, Options{
			WorkerURL:  ts.URL,
			HTTPClient: ts.Client(),
		})

		collector := flowztkcollect.New(crTask.OutPipe())

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(crTask, collector)

		err := sched.Run(context.Background())
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"cr:img1", "cr:img2"}, collector.Items())
	}

	t.Run("cloudrun alias works identically to flowztkcluster.NewTask", func(t *testing.T) {
		check(t, testScenario{
			name: "cloudrun alias works identically to flowztkcluster.NewTask",
		})
	})
}
