package main_test

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/errorz/must"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkbroadcast"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkbuffer"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfilter"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkflatmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeygroupmem"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmerge"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktopn"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/stretchr/testify/require"
)

func TestUnitPipelineScenarios(t *testing.T) {
	type testScenario struct {
		name string
		run  func(ctx context.Context, t *testing.T)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s.run(ctx, t)
	}

	t.Run("Scenario_1_Happy_Path_Vectorized_Streaming", func(t *testing.T) {
		check(t, testScenario{
			name: "Happy Path Vectorized Streaming",
			run: func(ctx context.Context, t *testing.T) {
				items := make([]int, 1000)
				for i := range items {
					items[i] = i + 1
				}

				srcPipe := sliceflowz.NewPipe(items, 100)
				filtered := flowztkfilter.Filter(srcPipe, func(x int) bool { return x%2 == 0 })
				mapped := flowztkmap.Map(filtered, func(x int) int { return x * 2 })
				buffered := flowztkbuffer.Buffer(mapped, flowz.BufferOptions{
					MinBytes: 1024,
					MaxBytes: 64 * 1024,
				})
				collector := flowztkcollect.New(buffered)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 4,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)

				result := collector.Items()
				require.Len(t, result, 500)

				expected := make([]int, 500)
				for i := range expected {
					expected[i] = (i + 1) * 4
				}
				require.Equal(t, expected, result)
			},
		})
	})

	t.Run("Scenario_2_Single_Thread_Cooperative_Execution", func(t *testing.T) {
		check(t, testScenario{
			name: "Single-Thread Cooperative Execution (MaxRoutines = 1)",
			run: func(ctx context.Context, t *testing.T) {
				items := make([]int, 1000)
				for i := range items {
					items[i] = i + 1
				}

				srcPipe := sliceflowz.NewPipe(items, 50)
				filtered := flowztkfilter.Filter(srcPipe, func(x int) bool { return x%2 == 0 })
				mapped := flowztkmap.Map(filtered, func(x int) int { return x * 2 })
				buffered := flowztkbuffer.Buffer(mapped, flowz.BufferOptions{
					MinBytes: 1024,
					MaxBytes: 32 * 1024,
				})
				collector := flowztkcollect.New(buffered)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 1,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)
				require.Len(t, collector.Items(), 500)
			},
		})
	})

	t.Run("Scenario_3_Byte_Bounded_Backpressure_And_Memory_Limits", func(t *testing.T) {
		check(t, testScenario{
			name: "Byte-Bounded Backpressure & Memory Limits",
			run: func(ctx context.Context, t *testing.T) {
				itemCount := 2000
				items := make([]int, itemCount)
				for i := range items {
					items[i] = i
				}

				// Tight buffer ceiling to provoke backpressure
				srcPipe := sliceflowz.NewPipe(items, 10)
				buffered := flowztkbuffer.Buffer(srcPipe, flowz.BufferOptions{
					MinBytes: 64,
					MaxBytes: 128,
				})
				slowPipe := flowztkmap.Map(buffered, func(x int) int {
					time.Sleep(100 * time.Microsecond)
					return x
				})
				collector := flowztkcollect.New(slowPipe)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 2,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)
				require.Len(t, collector.Items(), itemCount)
			},
		})
	})

	t.Run("Scenario_4_Context_Cancellation_And_Graceful_Teardown", func(t *testing.T) {
		check(t, testScenario{
			name: "Context Cancellation & Graceful Teardown",
			run: func(ctx context.Context, t *testing.T) {
				items := make([]int, 10000)
				for i := range items {
					items[i] = i
				}

				srcPipe := sliceflowz.NewPipe(items, 50)
				delayedPipe := flowztkmap.Map(srcPipe, func(x int) int {
					time.Sleep(10 * time.Millisecond)
					return x
				})
				collector := flowztkcollect.New(delayedPipe)

				cancelCtx, cancel := context.WithCancel(ctx)
				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 4,
				})
				sched.Register(collector)

				err := sched.Start(cancelCtx)
				require.NoError(t, err)

				// Cancel pipeline execution mid-stream
				time.Sleep(20 * time.Millisecond)
				cancel()

				err = sched.Wait()
				require.ErrorIs(t, err, context.Canceled)
			},
		})
	})

	t.Run("Scenario_5_Fail_Fast_And_Multi_Error_Aggregation", func(t *testing.T) {
		check(t, testScenario{
			name: "Fail-Fast & Multi-Error Aggregation",
			run: func(ctx context.Context, t *testing.T) {
				items := make([]int, 500)
				for i := range items {
					items[i] = i
				}

				srcPipe := sliceflowz.NewPipe(items, 25)
				simulatedErr := errors.New("simulated fatal stage failure")

				failingPipe := flowztkmap.Map(srcPipe, func(x int) int {
					if x == 50 {
						must.Check(simulatedErr)
					}
					return x
				})
				collector := flowztkcollect.New(failingPipe)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 4,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.Error(t, err)
				require.ErrorContains(t, err, "simulated fatal stage failure")
			},
		})
	})

	t.Run("Scenario_6_Complex_Diamond_DAG_And_High_Concurrency_Fan_In", func(t *testing.T) {
		check(t, testScenario{
			name: "Complex Diamond DAG & High-Concurrency Fan-In",
			run: func(ctx context.Context, t *testing.T) {
				itemCount := 10000
				items := make([]int, itemCount)
				for i := range items {
					items[i] = i + 1
				}

				srcPipe := sliceflowz.NewPipe(items, 100)
				pipeA, pipeB := flowztkbroadcast.Broadcast(srcPipe)

				branchA := flowztkmap.Map(
					flowztkfilter.Filter(pipeA, func(x int) bool { return x%2 != 0 }),
					func(x int) int { return x * 10 },
				)

				branchB := flowztkmap.Map(
					flowztkfilter.Filter(pipeB, func(x int) bool { return x%2 == 0 }),
					func(x int) int {
						if x%100 == 0 {
							time.Sleep(50 * time.Microsecond)
						}
						return x * 10
					},
				)

				merged := flowztkmerge.Merge(branchA, branchB)
				buffered := flowztkbuffer.Buffer(merged, flowz.BufferOptions{
					MinBytes: 4 * 1024,
					MaxBytes: 128 * 1024,
				})
				collector := flowztkcollect.New(buffered)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 32,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)

				results := collector.Items()
				require.Len(t, results, itemCount)

				seen := make(map[int]bool, itemCount)
				for _, v := range results {
					require.False(t, seen[v], "duplicate item detected: %d", v)
					seen[v] = true
				}
				require.Len(t, seen, itemCount)
			},
		})
	})

	t.Run("Scenario_7_High_Volume_Stress_Test", func(t *testing.T) {
		check(t, testScenario{
			name: "High-Volume Stress Test (50,000+ Items)",
			run: func(ctx context.Context, t *testing.T) {
				itemCount := 50000
				items := make([]int, itemCount)
				for i := range items {
					items[i] = i + 1
				}

				srcPipe := sliceflowz.NewPipe(items, 500)
				filtered := flowztkfilter.Filter(srcPipe, func(x int) bool { return x%2 == 0 })
				mapped := flowztkmap.Map(filtered, func(x int) int { return x * 2 })
				buffered := flowztkbuffer.Buffer(mapped, flowz.BufferOptions{
					MinBytes: 16 * 1024,
					MaxBytes: 64 * 1024,
				})
				collector := flowztkcollect.New(buffered)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 16,
				})
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)
				require.Len(t, collector.Items(), 25000)
			},
		})
	})

	t.Run("Scenario_8_Declarative_WordCount_Pipeline", func(t *testing.T) {
		check(t, testScenario{
			name: "Declarative WordCount Pipeline",
			run: func(ctx context.Context, t *testing.T) {
				inputText := "the quick brown fox jumps over the lazy dog\nthe fox was quick and the dog was lazy"
				reader := strings.NewReader(inputText)

				wordRegex := regexp.MustCompile(`[a-zA-Z0-9]+`)

				lineTask, linePipe := flowztkio.FromLines(reader, flowztkio.LineOptions{BatchSize: 1})

				wordsPipe := flowztkflatmap.FlatMap(linePipe, func(line string) []string {
					matches := wordRegex.FindAllString(line, -1)
					res := make([]string, len(matches))
					for i, m := range matches {
						res[i] = strings.ToLower(m)
					}
					return res
				})

				kvPipe := flowztkmap.Map(wordsPipe, func(w string) flowztkkey.KV[string, int] {
					return flowztkkey.KV[string, int]{Key: w, Value: 1}
				})

				reduceTask, countPipe := flowztkkeygroupmem.Reduce(kvPipe, flowztkkeygroupmem.Options{
					BatchSize:      10,
					MaxConcurrency: 2,
				}, func(a, b int) int {
					return a + b
				})

				topTask, topPipe := flowztktopn.TopN(countPipe, flowztktopn.Options[flowztkkey.KV[string, int]]{
					N: 3,
					Less: func(a, b flowztkkey.KV[string, int]) bool {
						if a.Value != b.Value {
							return a.Value > b.Value
						}
						return a.Key < b.Key
					},
					BatchSize: 10,
				})

				collector := flowztkcollect.New(topPipe)

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 4,
				})
				sched.Register(lineTask)
				sched.Register(reduceTask)
				sched.Register(topTask)
				sched.Register(collector)

				err := sched.Run(ctx)
				require.NoError(t, err)

				results := collector.Items()
				require.Len(t, results, 3)

				require.Equal(t, "the", results[0].Key)
				require.Equal(t, 4, results[0].Value)

				require.Equal(t, "dog", results[1].Key)
				require.Equal(t, 2, results[1].Value)

				require.Equal(t, "fox", results[2].Key)
				require.Equal(t, 2, results[2].Value)
			},
		})
	})

	t.Run("Scenario_9_Empty_Input_Stream_Cascading_Finalization", func(t *testing.T) {
		check(t, testScenario{
			name: "Empty Input Stream Cascading Finalization",
			run: func(ctx context.Context, t *testing.T) {
				reader := strings.NewReader("")

				lineTask, linePipe := flowztkio.FromLines(reader, flowztkio.LineOptions{BatchSize: 1})

				wordsPipe := flowztkflatmap.FlatMap(linePipe, func(line string) []string {
					return strings.Fields(line)
				})

				kvPipe := flowztkmap.Map(wordsPipe, func(w string) flowztkkey.KV[string, int] {
					return flowztkkey.KV[string, int]{Key: w, Value: 1}
				})

				reduceTask, countPipe := flowztkkeygroupmem.Reduce(kvPipe, flowztkkeygroupmem.Options{
					BatchSize:      10,
					MaxConcurrency: 2,
				}, func(a, b int) int {
					return a + b
				})

				var reduceRun atomic.Int32
				wrappedReduce := &taskWrapper{
					Task: reduceTask,
					onRun: func() {
						reduceRun.Add(1)
					},
				}

				topTask, topPipe := flowztktopn.TopN(countPipe, flowztktopn.Options[flowztkkey.KV[string, int]]{
					N: 3,
					Less: func(a, b flowztkkey.KV[string, int]) bool {
						return a.Value > b.Value
					},
					BatchSize: 10,
				})

				var topRun atomic.Int32
				wrappedTop := &taskWrapper{
					Task: topTask,
					onRun: func() {
						topRun.Add(1)
					},
				}

				var collectorRun atomic.Int32
				collector := flowztkcollect.New(topPipe)
				wrappedCollector := &taskWrapper{
					Task: collector,
					onRun: func() {
						collectorRun.Add(1)
					},
				}

				sched := scheduler.New(scheduler.Options{
					MaxRoutines: 4,
				})
				sched.Register(lineTask)
				sched.Register(wrappedReduce)
				sched.Register(wrappedTop)
				sched.Register(wrappedCollector)

				err := sched.Run(ctx)
				require.NoError(t, err)

				t.Logf("reduceRun: %d, topRun: %d, collectorRun: %d", reduceRun.Load(), topRun.Load(), collectorRun.Load())
				require.True(t, reduceRun.Load() > 0, "reduceTask should have executed")
				require.True(t, topRun.Load() > 0, "topTask should have executed")
				require.True(t, collectorRun.Load() > 0, "collector should have executed")

				// After sched.Run finishes, verify that intermediate output pipes were properly finalized and closed!
				checkCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
				defer cancel()

				var splitBuf [1]flowz.Split[flowztkkey.KV[string, int]]
				n, countPipeErr := countPipe.ReadSplits(checkCtx, splitBuf[:])
				t.Logf("countPipeErr: %v, n: %d", countPipeErr, n)
				require.Equal(t, io.EOF, countPipeErr, "countPipe should be closed with io.EOF by reduceTask finalization")

				_, topPipeErr := topPipe.ReadSplits(checkCtx, splitBuf[:])
				require.Equal(t, io.EOF, topPipeErr, "topPipe should be closed with io.EOF by topTask finalization")
			},
		})
	})
}

type taskWrapper struct {
	task.Task
	onRun func()
}

func (w *taskWrapper) RunOne(ctx context.Context) error {
	w.onRun()
	return w.Task.RunOne(ctx)
}

func (w *taskWrapper) RunFinalize(ctx context.Context) error {
	return w.Task.RunFinalize(ctx)
}
