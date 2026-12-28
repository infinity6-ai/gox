package flowztkkey_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitKeyBy(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	src := sliceflowz.NewPipe([]string{"cat", "elephant"}, 1)
	keyed := flowztkkey.KeyBy(src, func(s string) int { return len(s) })
	collector := flowztkcollect.New(keyed)

	sched := scheduler.New(scheduler.Options{MaxRoutines: 2})
	sched.Register(collector)
	err := sched.Run(ctx)
	require.NoError(t, err)

	items := collector.Items()
	require.Len(t, items, 2)
	require.Equal(t, 3, items[0].Key)
	require.Equal(t, "cat", items[0].Value)
	require.Equal(t, 8, items[1].Key)
	require.Equal(t, "elephant", items[1].Value)
}

func TestUnitKVByteSize(t *testing.T) {
	kv := flowztkkey.KV[string, int]{Key: "hello", Value: 42}
	require.Greater(t, kv.ByteSize(), 0)
}
