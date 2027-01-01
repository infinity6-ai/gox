package flowztkkey_test

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type contextKey string

func TestUnitMapTransform(t *testing.T) {
	type testScenario struct {
		name        string
		items       []int
		batchSize   int
		expectError bool
		errorMsg    string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.WithValue(context.Background(), contextKey("prefix"), "key-")

		src := sliceflowz.NewPipe(s.items, s.batchSize)
		mapped := flowztkkey.Map(src, func(c context.Context, x int) (string, error) {
			prefix := c.Value(contextKey("prefix")).(string)
			if x == -1 {
				return "", fmt.Errorf("invalid value -1")
			}
			return fmt.Sprintf("%s%d", prefix, x*2), nil
		})

		readyAware, ok := mapped.(flowz.ReadinessAware)
		require.True(t, ok)
		require.True(t, readyAware.IsReadyNewSplits() > 0)
		require.False(t, readyAware.IsFull())

		var allTransformed []flowztkkey.KV[string, int]
		splitBuf := make([]flowz.Split[flowztkkey.KV[string, int]], 2)

		var testErr error
	outer:
		for {
			n, err := mapped.ReadSplits(ctx, splitBuf)
			if err != nil && err != io.EOF {
				testErr = err
				break
			}
			if err == io.EOF && n == 0 {
				break
			}
			for i := 0; i < n; i++ {
				sp := splitBuf[i]
				dst := make([]flowztkkey.KV[string, int], s.batchSize*2)
				for {
					readN, rErr := sp.Read(ctx, dst, len(dst))
					if readN > 0 {
						allTransformed = append(allTransformed, dst[:readN]...)
					}
					if rErr != nil {
						if rErr != io.EOF {
							testErr = rErr
						}
						require.NoError(t, sp.Close())
						if rErr != io.EOF {
							break outer
						}
						break
					}
				}
			}
		}

		if s.expectError {
			require.Error(t, testErr)
			require.Contains(t, testErr.Error(), s.errorMsg)
		} else {
			require.NoError(t, testErr)
			require.Len(t, allTransformed, len(s.items))
			for i, item := range s.items {
				expectedKey := fmt.Sprintf("key-%d", item*2)
				require.Equal(t, expectedKey, allTransformed[i].Key)
				require.Equal(t, item, allTransformed[i].Value)
			}
		}
	}

	t.Run("Valid items mapped correctly", func(t *testing.T) {
		check(t, testScenario{
			name:        "50 items in batches of 10",
			items:       makeItems(50),
			batchSize:   10,
			expectError: false,
		})
	})

	t.Run("Error propagation from map function", func(t *testing.T) {
		check(t, testScenario{
			name:        "Item -1 triggers error",
			items:       []int{1, 2, -1, 4, 5},
			batchSize:   2,
			expectError: true,
			errorMsg:    "failed to map key: invalid value -1",
		})
	})
}

func makeItems(n int) []int {
	items := make([]int, n)
	for i := range items {
		items[i] = i + 1
	}
	return items
}

func TestUnitMapSchedulerIntegration(t *testing.T) {
	type testScenario struct {
		name        string
		items       []int
		expectError bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		src := sliceflowz.NewPipe(s.items, 2)
		mapped := flowztkkey.Map(src, func(c context.Context, x int) (string, error) {
			if x == -1 {
				return "", fmt.Errorf("invalid value -1")
			}
			return fmt.Sprintf("key-%d", x), nil
		})

		collector := flowztkcollect.New(mapped)
		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(collector)

		err := sched.Run(ctx)
		if s.expectError {
			require.Error(t, err)
			require.Contains(t, err.Error(), "invalid value -1")
		} else {
			require.NoError(t, err)
			outItems := collector.Items()
			require.Len(t, outItems, len(s.items))
			for i, item := range s.items {
				require.Equal(t, fmt.Sprintf("key-%d", item), outItems[i].Key)
				require.Equal(t, item, outItems[i].Value)
			}
		}
	}

	t.Run("map integrates with scheduler successfully", func(t *testing.T) {
		check(t, testScenario{
			name:        "valid elements",
			items:       []int{1, 2, 3, 4, 5},
			expectError: false,
		})
	})

	t.Run("map integrates with scheduler propagating errors", func(t *testing.T) {
		check(t, testScenario{
			name:        "invalid element triggers task failure",
			items:       []int{1, 2, -1, 4},
			expectError: true,
		})
	})
}
