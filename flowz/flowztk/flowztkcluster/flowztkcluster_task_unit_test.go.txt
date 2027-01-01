package flowztkcluster_test

import . "github.com/infinity6-ai/gox/flowz/flowztk/flowztkcluster"

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/clusterframe"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitFlowztkCluster(t *testing.T) {
	type testScenario struct {
		name     string
		input    []string
		expected []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		codec := element.DefaultCodec[string]()

		// Mock remote worker server
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for {
				data, err := clusterframe.ReadFrame(r.Body)
				if err == io.EOF {
					break
				}
				require.NoError(t, err)

				val, dErr := codec.Decode(data)
				require.NoError(t, dErr)

				outData, eErr := codec.Encode(val+"_echo", nil)
				require.NoError(t, eErr)

				require.NoError(t, clusterframe.WriteFrame(w, outData))
			}
		}))
		defer server.Close()

		pw := flowz.NewPipe[string](flowz.BufferOptions{MinBytes: 1024, MaxBytes: 1024 * 1024})
		if len(s.input) > 0 {
			sp := flowz.NewSliceSplit(s.input, true)
			_, err := pw.SendSplits(ctx, []flowz.Split[string]{sp})
			require.NoError(t, err)
		}
		pw.Close()

		cTask := NewTask[string, string]("echo_task", pw.GetPipe(), TaskOptions{
			WorkerURL:      server.URL,
			MaxConcurrency: 2,
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 4})
		sched.Register(cTask)

		require.NoError(t, sched.Start(ctx))

		outPipe := cTask.OutPipe()
		var outItems []string
		splitBuf := make([]flowz.Split[string], 2)
		for {
			n, err := outPipe.ReadSplits(ctx, splitBuf)
			for i := 0; i < n; i++ {
				elemBuf := make([]string, 10)
				for {
					nr, rErr := splitBuf[i].Read(ctx, elemBuf, len(elemBuf))
					if nr > 0 {
						outItems = append(outItems, elemBuf[:nr]...)
					}
					if rErr == io.EOF {
						break
					}
					require.NoError(t, rErr)
				}
				splitBuf[i].Close()
			}
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
		}

		require.NoError(t, sched.Wait())
		require.Equal(t, s.expected, outItems)
	}

	t.Run("Scenario_Echo_Remote_Worker", func(t *testing.T) {
		check(t, testScenario{
			name:     "echo splits from remote worker",
			input:    []string{"a", "b", "c"},
			expected: []string{"a_echo", "b_echo", "c_echo"},
		})
	})
}
