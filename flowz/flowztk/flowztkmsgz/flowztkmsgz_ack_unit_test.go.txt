package flowztkmsgz_test

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkbroadcast"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmsgz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktap"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/msgz/msgz"
	"github.com/infinity6-ai/gox/msgz/msgz/filemsgz"
	"github.com/stretchr/testify/require"
)

func TestUnitPullLimitedProcessAndAck(t *testing.T) {
	type testScenario struct {
		name         string
		numbers      []int
		pullLimit    int
		expectedSum  int64
		remainCount  int
		remainingSum int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tmpDir := pathz.MustParse(filez.CreateTempDir("test-pull-and-ack"))
		defer os.RemoveAll(tmpDir.String())

		store := filemsgz.NewMessageStore(ctx, tmpDir)
		defer store.Close()

		topic := "pipeline-topic"

		// 1. Publish messages with numbers stored in Payload
		var msgs []*msgz.Message
		for _, n := range s.numbers {
			msgs = append(msgs, &msgz.Message{Payload: []byte(strconv.Itoa(n))})
		}
		store.Publish(ctx, topic, &msgz.Messages{Messages: msgs})

		// 2. Pull limited messages from store
		pullTask, msgPipe, err := flowztkmsgz.PullLimited(ctx, store, flowztkmsgz.PullOptions{
			Sub:   topic,
			Limit: s.pullLimit,
		})
		require.NoError(t, err)

		// 3. Process messages: deserialize payload numbers and sum them
		var sum atomic.Int64
		var processedCount atomic.Int64
		processedPipe := flowztktap.Tap(msgPipe, func(m *msgz.ManagedMessage) {
			val, parseErr := strconv.ParseInt(string(m.Message.Payload), 10, 64)
			require.NoError(t, parseErr)
			sum.Add(val)
			processedCount.Add(1)
		})

		// 4. Map processed messages to their AckIds
		ackPipe := flowztkmap.Map(processedPipe, func(m *msgz.ManagedMessage) string {
			return m.AckId
		})

		// 5. Create Ack task
		ackTask, err := flowztkmsgz.Ack(ctx, store, ackPipe, flowztkmsgz.AckOptions{})
		require.NoError(t, err)

		// 6. Register tasks in scheduler and run pipeline
		sched := scheduler.New(scheduler.Options{})
		sched.Register(pullTask)
		sched.Register(ackTask)

		err = sched.Run(ctx)
		require.NoError(t, err)

		// Verify processed messages and sum
		require.Equal(t, int64(s.pullLimit), processedCount.Load())
		require.Equal(t, s.expectedSum, sum.Load())

		// Verify remaining unpulled messages in store
		remaining := store.Pull(ctx, topic, 10, msgz.PullOptions{})
		require.Len(t, remaining.Messages, s.remainCount)

		var remSum int64
		for _, m := range remaining.Messages {
			v, parseErr := strconv.ParseInt(string(m.Message.Payload), 10, 64)
			require.NoError(t, parseErr)
			remSum += v
		}
		require.Equal(t, s.remainingSum, remSum)
	}

	t.Run("Pull subset, sum numbers, and ack", func(t *testing.T) {
		check(t, testScenario{
			name:         "pull 3 of 5, sum=60, remain=90",
			numbers:      []int{10, 20, 30, 40, 50},
			pullLimit:    3,
			expectedSum:  60, // 10 + 20 + 30
			remainCount:  2,
			remainingSum: 90, // 40 + 50
		})
	})

	t.Run("Pull all, sum numbers, and ack", func(t *testing.T) {
		check(t, testScenario{
			name:         "pull 4 of 4, sum=100, remain=0",
			numbers:      []int{15, 25, 35, 25},
			pullLimit:    4,
			expectedSum:  100, // 15 + 25 + 35 + 25
			remainCount:  0,
			remainingSum: 0,
		})
	})
}

func TestUnitPullProcessBroadcastAndAck(t *testing.T) {
	type testScenario struct {
		name        string
		numbers     []int
		pullLimit   int
		expectedSum int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tmpDir := pathz.MustParse(filez.CreateTempDir("test-broadcast-ack"))
		defer os.RemoveAll(tmpDir.String())

		store := filemsgz.NewMessageStore(ctx, tmpDir)
		defer store.Close()

		topic := "broadcast-topic"

		var msgs []*msgz.Message
		for _, n := range s.numbers {
			msgs = append(msgs, &msgz.Message{Payload: []byte(strconv.Itoa(n))})
		}
		store.Publish(ctx, topic, &msgz.Messages{Messages: msgs})

		pullTask, msgPipe, err := flowztkmsgz.PullLimited(ctx, store, flowztkmsgz.PullOptions{
			Sub:   topic,
			Limit: s.pullLimit,
		})
		require.NoError(t, err)

		// Broadcast into 2 branches: one for collecting/summing, one for acknowledging
		branchProcess, branchAck := flowztkbroadcast.Broadcast(msgPipe)

		// Branch 1: parse payload numbers and collect them
		numPipe := flowztkmap.Map(branchProcess, func(m *msgz.ManagedMessage) int {
			val, _ := strconv.Atoi(string(m.Message.Payload))
			return val
		})
		collector := flowztkcollect.New(numPipe)

		// Branch 2: extract AckIds and acknowledge them
		ackPipe := flowztkmap.Map(branchAck, func(m *msgz.ManagedMessage) string {
			return m.AckId
		})
		ackTask, err := flowztkmsgz.Ack(ctx, store, ackPipe, flowztkmsgz.AckOptions{})
		require.NoError(t, err)

		sched := scheduler.New(scheduler.Options{})
		sched.Register(pullTask)
		sched.Register(collector)
		sched.Register(ackTask)

		err = sched.Run(ctx)
		require.NoError(t, err)

		// Sum the collected numbers
		collected := collector.Items()
		require.Len(t, collected, s.pullLimit)
		total := 0
		for _, n := range collected {
			total += n
		}
		require.Equal(t, s.expectedSum, total)

		// Verify acknowledged messages are gone from store
		remaining := store.Pull(ctx, topic, 10, msgz.PullOptions{})
		require.Len(t, remaining.Messages, len(s.numbers)-s.pullLimit)
	}

	t.Run("Broadcast to collector and ack task", func(t *testing.T) {
		check(t, testScenario{
			name:        "sum collected and ack",
			numbers:     []int{1, 2, 3, 4, 5},
			pullLimit:   3,
			expectedSum: 6, // 1 + 2 + 3
		})
	})
}

func TestUnitAck(t *testing.T) {
	type testScenario struct {
		name       string
		totalMsgs  int
		ackCount   int
		expectLeft int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		tmpDir := pathz.MustParse(filez.CreateTempDir("test-ack"))
		defer os.RemoveAll(tmpDir.String())

		store := filemsgz.NewMessageStore(ctx, tmpDir)
		defer store.Close()

		topic := "acksub"

		var msgs []*msgz.Message
		for i := 0; i < s.totalMsgs; i++ {
			msgs = append(msgs, &msgz.Message{Payload: []byte("payload")})
		}
		store.Publish(ctx, topic, &msgz.Messages{Messages: msgs})

		pulled := store.Pull(ctx, topic, 10, msgz.PullOptions{})
		require.Len(t, pulled.Messages, s.totalMsgs)

		var ackIds []string
		for i := 0; i < s.ackCount; i++ {
			ackIds = append(ackIds, pulled.Messages[i].AckId)
		}

		pw := flowz.NewPipe[string](flowz.BufferOptions{})
		go func(bgCtx context.Context) {
			sp := flowz.NewSliceSplit(ackIds, false)
			pw.SendSplits(bgCtx, []flowz.Split[string]{sp})
			pw.Close()
		}(ctx)

		ackTask, err := flowztkmsgz.Ack(ctx, store, pw.GetPipe(), flowztkmsgz.AckOptions{})
		require.NoError(t, err)

		sched := scheduler.New(scheduler.Options{})
		sched.Register(ackTask)

		err = sched.Run(ctx)
		require.NoError(t, err)

		// Check how many remain in the store
		remaining := store.Pull(ctx, topic, 10, msgz.PullOptions{})
		require.Len(t, remaining.Messages, s.expectLeft)
	}

	t.Run("Ack all pulled messages", func(t *testing.T) {
		check(t, testScenario{
			name:       "ack all",
			totalMsgs:  3,
			ackCount:   3,
			expectLeft: 0,
		})
	})

	t.Run("Ack partial pulled messages", func(t *testing.T) {
		// When not all messages are acked, the remaining fetched files stay fetched
		// so pulling again returns 0.
		check(t, testScenario{
			name:       "ack partial",
			totalMsgs:  3,
			ackCount:   1,
			expectLeft: 0,
		})
	})
}
