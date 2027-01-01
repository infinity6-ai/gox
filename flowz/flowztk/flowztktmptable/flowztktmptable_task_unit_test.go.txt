package flowztktmptable_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktmptable"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type UserRecord struct {
	ID     int    `json:"id"`
	Tenant string `json:"tenant"`
	Action string `json:"action"`
}

func TestUnitTmpTableStagingAndReplay(t *testing.T) {
	type testScenario struct {
		name              string
		input             []UserRecord
		resplit           flowztktmptable.ResplitFunc
		expectedCount     int
		expectedChunksMin int
		expectErr         string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		in := sliceflowz.NewPipe(s.input, 2) // small batch size forces multiple splits

		taskStage, factory, err := flowztktmptable.New(in, flowztktmptable.Options[UserRecord]{
			Route: func(ctx context.Context, info flowztktmptable.Info, elem UserRecord) (*hivepartz.HiveParts, error) {
				if elem.Tenant == "SKIP" {
					return nil, nil // cleanly skip
				}
				if elem.Tenant == "ERROR" {
					return nil, fmt.Errorf("injected route error for ERROR tenant")
				}
				parts := hivepartz.New()
				parts.MustAdd("tenant", elem.Tenant)
				return parts, nil
			},
		})
		require.NoError(t, err)
		defer factory.Close()

		sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
		sched.Register(taskStage)
		runErr := sched.Run(ctx)

		if s.expectErr != "" {
			require.Error(t, runErr)
			require.Contains(t, runErr.Error(), s.expectErr)
			return
		}

		require.NoError(t, runErr)

		// Test Elements replay
		elemPipe, err := factory.Elements(flowztktmptable.ElementOptions[UserRecord]{
			Resplit: s.resplit,
		})
		require.NoError(t, err)

		replayed, err := flowztkcollect.Collect(ctx, elemPipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Len(t, replayed, s.expectedCount)

		// Test Chunks replay
		chunkPipe, err := factory.Chunks(flowztktmptable.ChunkOptions{
			Resplit: s.resplit,
		})
		require.NoError(t, err)

		chunks, err := flowztkcollect.Collect(ctx, chunkPipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.True(t, len(chunks) >= s.expectedChunksMin)

		for _, c := range chunks {
			require.NotNil(t, c.Url)
			require.True(t, len(c.Data) > 0)
		}
	}

	t.Run("stage and replay all elements and chunks with identity resplit", func(t *testing.T) {
		check(t, testScenario{
			name: "stage and replay all elements and chunks with identity resplit",
			input: []UserRecord{
				{ID: 1, Tenant: "alpha", Action: "login"},
				{ID: 2, Tenant: "beta", Action: "click"},
				{ID: 3, Tenant: "alpha", Action: "logout"},
				{ID: 4, Tenant: "SKIP", Action: "ignored"},
				{ID: 5, Tenant: "gamma", Action: "view"},
			},
			resplit:           nil, // default identity
			expectedCount:     4,   // SKIP was omitted
			expectedChunksMin: 3,
		})
	})

	t.Run("coalesce all parts of each partition into single split via ResplitSingleFile", func(t *testing.T) {
		check(t, testScenario{
			name: "coalesce all parts of each partition into single split via ResplitSingleFile",
			input: []UserRecord{
				{ID: 1, Tenant: "alpha", Action: "login"},
				{ID: 2, Tenant: "beta", Action: "click"},
				{ID: 3, Tenant: "alpha", Action: "logout"},
				{ID: 4, Tenant: "beta", Action: "hover"},
				{ID: 5, Tenant: "alpha", Action: "relogin"},
			},
			resplit:           flowztktmptable.ResplitSingleFile(),
			expectedCount:     5,
			expectedChunksMin: 2, // at least 1 chunk per coalesced partition split
		})
	})

	t.Run("filter and prune partitions via custom Resplit plan", func(t *testing.T) {
		check(t, testScenario{
			name: "filter and prune partitions via custom Resplit plan",
			input: []UserRecord{
				{ID: 1, Tenant: "alpha", Action: "login"},
				{ID: 2, Tenant: "beta", Action: "click"},
				{ID: 3, Tenant: "alpha", Action: "logout"},
				{ID: 4, Tenant: "gamma", Action: "view"},
			},
			resplit: func(ctx context.Context, discovered map[flowztktmptable.PartRef]flowztktmptable.PartInfo) (map[flowztktmptable.PartRef][]flowztktmptable.PartRef, error) {
				plan := make(map[flowztktmptable.PartRef][]flowztktmptable.PartRef)
				for part := range discovered {
					// Only keep alpha partition, prune beta and gamma
					if part.Hive == "tenant=alpha" {
						plan[part] = []flowztktmptable.PartRef{part}
					}
				}
				return plan, nil
			},
			expectedCount:     2, // only alpha records
			expectedChunksMin: 1,
		})
	})

	t.Run("route error halts staging task", func(t *testing.T) {
		check(t, testScenario{
			name: "route error halts staging task",
			input: []UserRecord{
				{ID: 1, Tenant: "alpha", Action: "login"},
				{ID: 2, Tenant: "ERROR", Action: "boom"},
			},
			expectErr: "injected route error for ERROR tenant",
		})
	})
}

func TestUnitTmpTableFactoryLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	records := []UserRecord{
		{ID: 1, Tenant: "alpha", Action: "login"},
		{ID: 2, Tenant: "beta", Action: "click"},
	}

	in := sliceflowz.NewPipe(records, len(records))
	taskStage, factory, err := flowztktmptable.New(in, flowztktmptable.Options[UserRecord]{
		Route: func(ctx context.Context, info flowztktmptable.Info, elem UserRecord) (*hivepartz.HiveParts, error) {
			p := hivepartz.New()
			p.MustAdd("tenant", elem.Tenant)
			return p, nil
		},
	})
	require.NoError(t, err)

	sched := scheduler.New(scheduler.Options{MaxRoutines: 1})
	sched.Register(taskStage)
	require.NoError(t, sched.Run(ctx))

	require.Equal(t, int64(2), factory.TotalElements())
	parts := factory.Partitions()
	require.Len(t, parts, 2)

	rootUrl := factory.RootUrl()
	require.NotNil(t, rootUrl)
	path := rootUrl.Path.String()
	_, statErr := os.Stat(path)
	require.NoError(t, statErr)

	// Close cleans up root directory
	require.NoError(t, factory.Close())
	_, statErrAfter := os.Stat(path)
	require.True(t, os.IsNotExist(statErrAfter))

	// Replay after close returns error
	_, elemErr := factory.Elements(flowztktmptable.ElementOptions[UserRecord]{})
	require.Error(t, elemErr)
	require.Contains(t, elemErr.Error(), "factory is closed")

	_, chunkErr := factory.Chunks(flowztktmptable.ChunkOptions{})
	require.Error(t, chunkErr)
	require.Contains(t, chunkErr.Error(), "factory is closed")
}
