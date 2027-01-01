package flowztkmsgz_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmsgz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/msgz/msgz"
	"github.com/infinity6-ai/gox/msgz/msgz/filemsgz"
	"github.com/stretchr/testify/require"
)

func TestUnitPullLimited(t *testing.T) {
	type testScenario struct {
		name          string
		publishCount  int
		limit         int
		expectedCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tmpDir := pathz.MustParse(filez.CreateTempDir("test-pull-limited"))
		defer os.RemoveAll(tmpDir.String())

		store := filemsgz.NewMessageStore(ctx, tmpDir)
		defer store.Close()

		topic := "testsub"

		var msgs []*msgz.Message
		for i := 0; i < s.publishCount; i++ {
			msgs = append(msgs, &msgz.Message{Payload: []byte("payload")})
		}
		store.Publish(ctx, topic, &msgz.Messages{Messages: msgs})

		opts := flowztkmsgz.PullOptions{
			Sub:   topic,
			Limit: s.limit,
		}

		pullTask, p, err := flowztkmsgz.PullLimited(ctx, store, opts)
		require.NoError(t, err)

		sched := scheduler.New(scheduler.Options{})
		sched.Register(pullTask)

		col := flowztkcollect.New(p)
		sched.Register(col)

		err = sched.Run(ctx)
		require.NoError(t, err)

		results := col.Items()
		require.Len(t, results, s.expectedCount)
		for _, res := range results {
			require.NotEmpty(t, res.AckId)
			require.NotEmpty(t, res.Message.Id)
		}
	}

	t.Run("Pull up to limit less than published", func(t *testing.T) {
		check(t, testScenario{
			name:          "limit less than published",
			publishCount:  5,
			limit:         3,
			expectedCount: 3,
		})
	})

	t.Run("Pull when published is less than limit", func(t *testing.T) {
		check(t, testScenario{
			name:          "limit more than published",
			publishCount:  2,
			limit:         5,
			expectedCount: 2,
		})
	})
}

func TestUnitPullLimitedHardLimit(t *testing.T) {
	type testScenario struct {
		name          string
		publishCount  int
		limit         int
		hardLimit     time.Time
		expectedCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		// Test uses normal non-canceled parent context to prove HardLimit does NOT require deadline suppression
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tmpDir := pathz.MustParse(filez.CreateTempDir("test-pull-hardlimit"))
		defer os.RemoveAll(tmpDir.String())

		store := filemsgz.NewMessageStore(ctx, tmpDir)
		defer store.Close()

		topic := "hardlimit-topic"

		var msgs []*msgz.Message
		for i := 0; i < s.publishCount; i++ {
			msgs = append(msgs, &msgz.Message{Payload: []byte("payload")})
		}
		store.Publish(ctx, topic, &msgz.Messages{Messages: msgs})

		opts := flowztkmsgz.PullOptions{
			Sub:       topic,
			Limit:     s.limit,
			HardLimit: s.hardLimit,
		}

		pullTask, p, err := flowztkmsgz.PullLimited(ctx, store, opts)
		require.NoError(t, err)

		sched := scheduler.New(scheduler.Options{})
		sched.Register(pullTask)

		col := flowztkcollect.New(p)
		sched.Register(col)

		// sched.Run must succeed cleanly with nil error (no context.DeadlineExceeded)
		err = sched.Run(ctx)
		require.NoError(t, err)

		results := col.Items()
		require.Len(t, results, s.expectedCount)
	}

	t.Run("HardLimit already expired before polling", func(t *testing.T) {
		check(t, testScenario{
			name:          "expired hardlimit stops immediately",
			publishCount:  5,
			limit:         5,
			hardLimit:     time.Now().Add(-1 * time.Second), // Already expired
			expectedCount: 0,
		})
	})

	t.Run("HardLimit in future allows pulling to limit", func(t *testing.T) {
		check(t, testScenario{
			name:          "future hardlimit allows normal pull",
			publishCount:  5,
			limit:         3,
			hardLimit:     time.Now().Add(10 * time.Second), // Plenty of time
			expectedCount: 3,
		})
	})
}
