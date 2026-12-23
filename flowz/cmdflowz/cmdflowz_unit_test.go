package cmdflowz_test

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/cluster"
	"github.com/infinity6-ai/gox/flowz/cmdflowz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/registry"
	"github.com/infinity6-ai/gox/flowz/version"
	"github.com/stretchr/testify/require"
)

func teardown() {
	registry.Reset()
}

func TestUnitCmdFlowzPrepare(t *testing.T) {
	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		cmd := cmdflowz.Prepare(context.Background())
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)
		require.Equal(t, version.Version(), cmd.Version)

		expectedSubs := []string{"version", "worker", "inspect", "run"}
		for _, sub := range expectedSubs {
			found := false
			for _, c := range cmd.Commands() {
				if c.Name() == sub {
					found = true
					break
				}
			}
			require.True(t, found, "expected subcommand %s", sub)
		}
	}

	t.Run("Prepare returns root command with all subcommands", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare returns root command with all subcommands",
			expectedName: "flowz",
		})
	})
}

func TestUnitCmdFlowzVersion(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var out bytes.Buffer
		cmd := cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{
			Out: &out,
		})
		cmd.SetArgs([]string{"version"})

		err := cmd.Execute()
		require.NoError(t, err)
		require.Contains(t, out.String(), version.Version())
	}

	t.Run("version prints application version", func(t *testing.T) {
		check(t, testScenario{name: "version prints application version"})
	})
}

func TestUnitCmdFlowzInspect(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		// 1. Inspect with no registered tasks
		var out bytes.Buffer
		cmd := cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{
			Out: &out,
		})
		cmd.SetArgs([]string{"inspect"})
		err := cmd.Execute()
		require.NoError(t, err)
		require.Contains(t, out.String(), "No tasks registered")

		// 2. Register tasks
		registry.RegisterTaskWithOptions("resize_image", func(in flowz.Pipe[string]) flowz.Pipe[int] {
			return flowztkmap.Map(in, func(s string) int { return len(s) })
		}, registry.Options{Description: "Resizes image URLs into byte size"})

		// 3. Inspect list
		out.Reset()
		cmd = cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{Out: &out})
		cmd.SetArgs([]string{"inspect"})
		err = cmd.Execute()
		require.NoError(t, err)
		require.Contains(t, out.String(), "resize_image")
		require.Contains(t, out.String(), "Pipe[string] -> Pipe[int]")
		require.Contains(t, out.String(), "Resizes image URLs into byte size")

		// 4. Inspect specific task
		out.Reset()
		cmd = cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{Out: &out})
		cmd.SetArgs([]string{"inspect", "resize_image"})
		err = cmd.Execute()
		require.NoError(t, err)
		require.Contains(t, out.String(), "Task:        resize_image")
		require.Contains(t, out.String(), "Signature:   Pipe[string] -> Pipe[int]")

		// 5. Inspect unknown task
		cmd = cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{})
		cmd.SetArgs([]string{"inspect", "unknown_task"})
		err = cmd.Execute()
		require.Error(t, err)
		require.Contains(t, err.Error(), "not found")
	}

	t.Run("inspect lists and displays detailed task signatures", func(t *testing.T) {
		check(t, testScenario{name: "inspect lists and displays detailed task signatures"})
	})
}

func TestUnitCmdFlowzWorker(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())

		var out bytes.Buffer
		cmd := cmdflowz.PrepareWithOptions(ctx, cmdflowz.PrepareOptions{
			Out: &out,
		})
		// Listen on random loopback port
		cmd.SetArgs([]string{"worker", "--addr", "127.0.0.1:0"})

		errCh := make(chan error, 1)
		go func() {
			errCh <- cmd.ExecuteContext(ctx)
		}()

		// Allow server to bind and start
		time.Sleep(50 * time.Millisecond)

		// Cancel context to trigger graceful shutdown
		cancel()

		select {
		case err := <-errCh:
			require.NoError(t, err)
		case <-time.After(3 * time.Second):
			t.Fatal("worker did not shut down within timeout")
		}

		require.Contains(t, out.String(), "flowz worker listening on")
	}

	t.Run("worker binds to port and shuts down gracefully on context cancellation", func(t *testing.T) {
		check(t, testScenario{
			name: "worker binds to port and shuts down gracefully on context cancellation",
		})
	})
}

func TestUnitCmdFlowzRun(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		defer teardown()

		// Register simple string reverser task
		registry.RegisterTask("uppercase", func(in flowz.Pipe[string]) flowz.Pipe[string] {
			return flowztkmap.Map(in, func(s string) string { return strings.ToUpper(s) })
		})

		// Prepare input frames: "hello", "world"
		var inBuf bytes.Buffer
		codec := element.StringCodec{}
		data1, _ := codec.Encode("hello", nil)
		data2, _ := codec.Encode("world", nil)
		require.NoError(t, cluster.WriteFrame(&inBuf, data1))
		require.NoError(t, cluster.WriteFrame(&inBuf, data2))

		var outBuf bytes.Buffer
		cmd := cmdflowz.PrepareWithOptions(context.Background(), cmdflowz.PrepareOptions{
			In:  &inBuf,
			Out: &outBuf,
		})
		cmd.SetArgs([]string{"run", "uppercase"})

		err := cmd.Execute()
		require.NoError(t, err)

		// Decode output frames
		res1, err := cluster.ReadFrame(&outBuf)
		require.NoError(t, err)
		str1, _ := codec.Decode(res1)
		require.Equal(t, "HELLO", str1)

		res2, err := cluster.ReadFrame(&outBuf)
		require.NoError(t, err)
		str2, _ := codec.Decode(res2)
		require.Equal(t, "WORLD", str2)
	}

	t.Run("run executes registered task over streaming frames", func(t *testing.T) {
		check(t, testScenario{
			name: "run executes registered task over streaming frames",
		})
	})
}
