package flowztkresplit_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkresplit"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

// drainSplits reads all splits and their elements from pipe into a slice of element slices.
func drainSplits[T any](ctx context.Context, p flowz.Pipe[T]) ([][]T, error) {
	var result [][]T
	for {
		var splitBuf [1]flowz.Split[T]
		n, err := p.ReadSplits(ctx, splitBuf[:])
		if err == io.EOF && n == 0 {
			break
		}
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("read splits: %w", err)
		}
		if n == 0 {
			continue
		}

		sp := splitBuf[0]
		var items []T
		buf := make([]T, 256)
		for {
			nr, rErr := sp.Read(ctx, buf, len(buf))
			if nr > 0 {
				items = append(items, buf[:nr]...)
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				_ = sp.Close()
				return nil, fmt.Errorf("read split elements: %w", rErr)
			}
		}
		_ = sp.Close()
		result = append(result, items)
	}
	return result, nil
}

func TestUnitResplitBalance(t *testing.T) {
	type testScenario struct {
		name          string
		input         []int
		chunkSize     int
		numSplits     int
		expectedSplit [][]int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.input, s.chunkSize)
		resplitTask, outPipe := flowztkresplit.ResplitBalance(srcPipe, s.numSplits, flowztkresplit.Options[int]{})

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 1,
		})
		sched.Register(resplitTask)

		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Equal(t, s.expectedSplit, splits)
	}

	t.Run("Scenario_EvenDistributionAcross3Splits", func(t *testing.T) {
		check(t, testScenario{
			name:      "evenly distributes 6 elements across 3 splits",
			input:     []int{1, 2, 3, 4, 5, 6},
			chunkSize: 2,
			numSplits: 3,
			expectedSplit: [][]int{
				{1, 4},
				{2, 5},
				{3, 6},
			},
		})
	})

	t.Run("Scenario_UnevenDistributionAcross4Splits", func(t *testing.T) {
		check(t, testScenario{
			name:      "distributes 5 elements across 4 splits with round-robin",
			input:     []int{10, 20, 30, 40, 50},
			chunkSize: 3,
			numSplits: 4,
			expectedSplit: [][]int{
				{10, 50},
				{20},
				{30},
				{40},
			},
		})
	})

	t.Run("Scenario_DefaultRouteIsBalance", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe([]int{1, 2, 3, 4}, 2)
		resplitTask, outPipe := flowztkresplit.New(srcPipe, 2, flowztkresplit.Options[int]{})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)

		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Equal(t, [][]int{{1, 3}, {2, 4}}, splits)
	})
}

func TestUnitResplitHash(t *testing.T) {
	type user struct {
		ID   string
		Name string
	}

	type testScenario struct {
		name          string
		users         []user
		numSplits     int
		checkSameHash bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe(s.users, 2)
		resplitTask, outPipe := flowztkresplit.ResplitHash(srcPipe, s.numSplits, func(u user) string {
			return u.ID
		}, flowztkresplit.Options[user]{})

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 4,
		})
		sched.Register(resplitTask)

		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Len(t, splits, s.numSplits)

		if s.checkSameHash {
			// Find which split contains "alice"
			var aliceSplitIdx int = -1
			for idx, sp := range splits {
				for _, u := range sp {
					if u.ID == "user-alice" {
						if aliceSplitIdx == -1 {
							aliceSplitIdx = idx
						} else {
							require.Equal(t, aliceSplitIdx, idx, "all user-alice elements must route to same split")
						}
					}
				}
			}
			require.NotEqual(t, -1, aliceSplitIdx)
		}
	}

	t.Run("Scenario_IdenticalKeysRouteToSameSplit", func(t *testing.T) {
		check(t, testScenario{
			name: "users with identical IDs land in the same partition split",
			users: []user{
				{ID: "user-alice", Name: "Alice 1"},
				{ID: "user-bob", Name: "Bob"},
				{ID: "user-alice", Name: "Alice 2"},
				{ID: "user-charlie", Name: "Charlie"},
				{ID: "user-alice", Name: "Alice 3"},
			},
			numSplits:     3,
			checkSameHash: true,
		})
	})

	t.Run("Scenario_HashKeyDirectValues", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := []string{"apple", "banana", "cherry", "apple", "date", "banana"}
		srcPipe := sliceflowz.NewPipe(items, 2)
		resplitTask, outPipe := flowztkresplit.New(srcPipe, 3, flowztkresplit.Options[string]{
			Route: flowztkresplit.Hash[string](3),
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)
		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Len(t, splits, 3)

		// Verify duplicate strings always land in the same bucket
		seenBucket := make(map[string]int)
		for bucketIdx, sp := range splits {
			for _, item := range sp {
				if prev, ok := seenBucket[item]; ok {
					require.Equal(t, prev, bucketIdx, "item %q routed to different splits", item)
				} else {
					seenBucket[item] = bucketIdx
				}
			}
		}
	})
}

func TestUnitResplitRandom(t *testing.T) {
	t.Run("Scenario_RandomWithSeedIsDeterministic", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := make([]int, 100)
		for i := range items {
			items[i] = i
		}

		runWithSeed := func(seed uint64) [][]int {
			srcPipe := sliceflowz.NewPipe(items, 10)
			resplitTask, outPipe := flowztkresplit.New(srcPipe, 4, flowztkresplit.Options[int]{
				Route: flowztkresplit.RandomWithSeed[int](4, seed),
			})

			sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
			sched.Register(resplitTask)
			err := sched.Run(ctx)
			require.NoError(t, err)

			splits, err := drainSplits(ctx, outPipe)
			require.NoError(t, err)
			return splits
		}

		run1 := runWithSeed(42)
		run2 := runWithSeed(42)
		require.Equal(t, run1, run2, "seeded random resplit must produce identical partitions")

		totalCount := 0
		for _, sp := range run1 {
			totalCount += len(sp)
		}
		require.Equal(t, 100, totalCount)
	})

	t.Run("Scenario_ResplitRandomDistributesElements", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := make([]int, 200)
		for i := range items {
			items[i] = i
		}

		srcPipe := sliceflowz.NewPipe(items, 20)
		resplitTask, outPipe := flowztkresplit.ResplitRandom(srcPipe, 4, flowztkresplit.Options[int]{})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)
		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Len(t, splits, 4)

		total := 0
		for _, sp := range splits {
			total += len(sp)
		}
		require.Equal(t, 200, total)
	})
}

func TestUnitResplitHooks(t *testing.T) {
	type testScenario struct {
		name        string
		beginPipe   func(ctx context.Context, pipe flowz.PipeInfo) (flowztkresplit.PipeConfig, error)
		beginSplit  func(ctx context.Context, split flowz.SplitInfo) (flowztkresplit.SplitConfig, error)
		route       func(ctx context.Context, split flowz.SplitInfo, elem int) (int, error)
		expectedErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe([]int{1, 2, 3, 4}, 2)
		resplitTask, outPipe := flowztkresplit.New(srcPipe, 2, flowztkresplit.Options[int]{
			BeginPipe:  s.beginPipe,
			BeginSplit: s.beginSplit,
			Route:      s.route,
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)

		err := sched.Run(ctx)
		if s.expectedErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Len(t, splits, 2)
	}

	t.Run("Scenario_BeginPipeSuccessAndConfigOverrides", func(t *testing.T) {
		pipeCalled := false
		check(t, testScenario{
			name: "BeginPipe sets pipe config overrides",
			beginPipe: func(ctx context.Context, pipe flowz.PipeInfo) (flowztkresplit.PipeConfig, error) {
				pipeCalled = true
				return flowztkresplit.PipeConfig{
					SplitsOrdered:   optionalz.Present(true),
					ElementsOrdered: optionalz.Present(true),
				}, nil
			},
			route: func(ctx context.Context, split flowz.SplitInfo, elem int) (int, error) {
				return elem % 2, nil
			},
		})
		require.True(t, pipeCalled)
	})

	t.Run("Scenario_BeginPipeErrorPropagates", func(t *testing.T) {
		check(t, testScenario{
			name: "BeginPipe error halts pipeline",
			beginPipe: func(ctx context.Context, pipe flowz.PipeInfo) (flowztkresplit.PipeConfig, error) {
				return flowztkresplit.PipeConfig{}, errors.New("custom begin pipe error")
			},
			expectedErr: "custom begin pipe error",
		})
	})

	t.Run("Scenario_BeginSplitErrorPropagates", func(t *testing.T) {
		check(t, testScenario{
			name: "BeginSplit error halts pipeline",
			beginSplit: func(ctx context.Context, split flowz.SplitInfo) (flowztkresplit.SplitConfig, error) {
				return flowztkresplit.SplitConfig{}, errors.New("custom begin split error")
			},
			expectedErr: "custom begin split error",
		})
	})

	t.Run("Scenario_RouteErrorPropagates", func(t *testing.T) {
		check(t, testScenario{
			name: "Route error halts pipeline",
			route: func(ctx context.Context, split flowz.SplitInfo, elem int) (int, error) {
				if elem == 3 {
					return 0, errors.New("failed routing element 3")
				}
				return 0, nil
			},
			expectedErr: "failed routing element 3",
		})
	})
}

func TestUnitResplitOutOfRange(t *testing.T) {
	type testScenario struct {
		name       string
		targetIdx  int
		numSplits  int
		wantErrMsg string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe([]int{42}, 1)
		resplitTask, _ := flowztkresplit.New(srcPipe, s.numSplits, flowztkresplit.Options[int]{
			Route: func(ctx context.Context, split flowz.SplitInfo, elem int) (int, error) {
				return s.targetIdx, nil
			},
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
		sched.Register(resplitTask)

		err := sched.Run(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), s.wantErrMsg)
	}

	t.Run("Scenario_NegativeIndexFails", func(t *testing.T) {
		check(t, testScenario{
			name:       "negative bucket index rejected",
			targetIdx:  -1,
			numSplits:  3,
			wantErrMsg: "out of range",
		})
	})

	t.Run("Scenario_IndexEqualNumSplitsFails", func(t *testing.T) {
		check(t, testScenario{
			name:       "bucket index equal to numSplits rejected",
			targetIdx:  3,
			numSplits:  3,
			wantErrMsg: "out of range",
		})
	})

	t.Run("Scenario_IndexGreaterThanNumSplitsFails", func(t *testing.T) {
		check(t, testScenario{
			name:       "bucket index greater than numSplits rejected",
			targetIdx:  10,
			numSplits:  3,
			wantErrMsg: "out of range",
		})
	})
}

func TestUnitResplitEmptyAndSingle(t *testing.T) {
	t.Run("Scenario_EmptyInputDefaultEmitEmptySplits", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		srcPipe := sliceflowz.NewPipe([]int{}, 10)
		resplitTask, outPipe := flowztkresplit.ResplitBalance(srcPipe, 3, flowztkresplit.Options[int]{})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)
		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Len(t, splits, 3)
		for _, sp := range splits {
			require.Empty(t, sp)
		}
	})

	t.Run("Scenario_EmptyInputOmitEmptySplits", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		emitEmpty := false
		srcPipe := sliceflowz.NewPipe([]int{}, 10)
		resplitTask, outPipe := flowztkresplit.New(srcPipe, 3, flowztkresplit.Options[int]{
			EmitEmptySplits: &emitEmpty,
		})

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(resplitTask)
		err := sched.Run(ctx)
		require.NoError(t, err)

		splits, err := drainSplits(ctx, outPipe)
		require.NoError(t, err)
		require.Empty(t, splits)
	})

	t.Run("Scenario_InvalidNumSplitsPanics", func(t *testing.T) {
		srcPipe := sliceflowz.NewPipe([]int{1}, 1)
		require.Panics(t, func() {
			flowztkresplit.ResplitBalance(srcPipe, 0, flowztkresplit.Options[int]{})
		})
		require.Panics(t, func() {
			flowztkresplit.ResplitBalance(srcPipe, -5, flowztkresplit.Options[int]{})
		})
	})
}

func TestUnitResplitConcurrency(t *testing.T) {
	t.Run("Scenario_HighVolumeStressWith10SplitsAndCollector", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		const totalItems = 10000
		const numSplits = 10
		items := make([]int, totalItems)
		for i := range items {
			items[i] = i
		}

		srcPipe := sliceflowz.NewPipe(items, 100)
		resplitTask, outPipe := flowztkresplit.ResplitHash(srcPipe, numSplits, func(v int) int {
			return v
		}, flowztkresplit.Options[int]{})

		collector := flowztkcollect.New(outPipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 8,
		})
		sched.Register(resplitTask, collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		collected := collector.Items()
		require.Len(t, collected, totalItems)

		// Verify every original item is present exactly once
		seen := make(map[int]bool, totalItems)
		for _, item := range collected {
			require.False(t, seen[item], "duplicate item detected: %d", item)
			seen[item] = true
		}
		require.Len(t, seen, totalItems)

		// Verify telemetry snapshot
		snap := resplitTask.StageSnapshot()
		require.Equal(t, int64(totalItems), snap.Snapshot().ElementsIn)
		require.Equal(t, int64(totalItems), snap.Snapshot().ElementsOut)
	})

	t.Run("Scenario_MultiWorkerOrderPreservationAcrossSplits", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		items := make([]int, 1000)
		for i := range items {
			items[i] = i
		}

		// Route all items to bucket 0 to test sequence ordering across input splits
		srcPipe := sliceflowz.NewPipe(items, 50)
		var callCount atomic.Int64
		resplitTask, outPipe := flowztkresplit.New(srcPipe, 1, flowztkresplit.Options[int]{
			Route: func(ctx context.Context, split flowz.SplitInfo, elem int) (int, error) {
				callCount.Add(1)
				return 0, nil
			},
		})

		collector := flowztkcollect.New(outPipe)

		sched := scheduler.New(scheduler.Options{
			MaxRoutines: 4,
		})
		sched.Register(resplitTask, collector)

		err := sched.Run(ctx)
		require.NoError(t, err)

		collected := collector.Items()
		require.Equal(t, items, collected)
		require.Equal(t, int64(1000), callCount.Load())
	})
}
