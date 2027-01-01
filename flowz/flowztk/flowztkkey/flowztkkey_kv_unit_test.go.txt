package flowztkkey_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/scheduler"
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

type userGroupKey struct {
	Tenant string
	Role   string
}

func TestUnitKVHash(t *testing.T) {
	type testScenario struct {
		kvA       flowztkkey.KV[string, int]
		kvB       flowztkkey.KV[string, int]
		wantEqual bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		hA := s.kvA.Hash()
		hB := s.kvB.Hash()
		if s.wantEqual {
			require.Equal(t, hA, hB)
		} else {
			require.NotEqual(t, hA, hB)
		}
	}

	t.Run("Same key with different value produces same hash", func(t *testing.T) {
		check(t, testScenario{
			kvA:       flowztkkey.KV[string, int]{Key: "order_123", Value: 100},
			kvB:       flowztkkey.KV[string, int]{Key: "order_123", Value: 999},
			wantEqual: true,
		})
	})

	t.Run("Different keys produce different hashes", func(t *testing.T) {
		check(t, testScenario{
			kvA:       flowztkkey.KV[string, int]{Key: "order_123", Value: 100},
			kvB:       flowztkkey.KV[string, int]{Key: "order_456", Value: 100},
			wantEqual: false,
		})
	})
}

func TestUnitKVHashComposite(t *testing.T) {
	type testScenario struct {
		kvA       flowztkkey.KV[userGroupKey, string]
		kvB       flowztkkey.KV[userGroupKey, string]
		wantEqual bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		hA := s.kvA.Hash()
		hB := s.kvB.Hash()
		if s.wantEqual {
			require.Equal(t, hA, hB)
		} else {
			require.NotEqual(t, hA, hB)
		}
	}

	t.Run("Composite struct key with identical fields produces identical hash", func(t *testing.T) {
		check(t, testScenario{
			kvA: flowztkkey.KV[userGroupKey, string]{
				Key:   userGroupKey{Tenant: "acme", Role: "admin"},
				Value: "data-1",
			},
			kvB: flowztkkey.KV[userGroupKey, string]{
				Key:   userGroupKey{Tenant: "acme", Role: "admin"},
				Value: "data-2",
			},
			wantEqual: true,
		})
	})

	t.Run("Composite struct key with different fields produces different hash", func(t *testing.T) {
		check(t, testScenario{
			kvA: flowztkkey.KV[userGroupKey, string]{
				Key:   userGroupKey{Tenant: "acme", Role: "admin"},
				Value: "data-1",
			},
			kvB: flowztkkey.KV[userGroupKey, string]{
				Key:   userGroupKey{Tenant: "acme", Role: "viewer"},
				Value: "data-1",
			},
			wantEqual: false,
		})
	})
}

func TestUnitKVBucket(t *testing.T) {
	type testScenario struct {
		kv         flowztkkey.KV[string, string]
		numBuckets int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		b := s.kv.Bucket(s.numBuckets)
		require.GreaterOrEqual(t, b, 0)
		require.Less(t, b, s.numBuckets)
	}

	t.Run("Bucket within partition bounds", func(t *testing.T) {
		check(t, testScenario{
			kv:         flowztkkey.KV[string, string]{Key: "customer_99", Value: "active"},
			numBuckets: 8,
		})
	})

	t.Run("Single bucket is 0", func(t *testing.T) {
		kv := flowztkkey.KV[string, string]{Key: "item", Value: "val"}
		require.Equal(t, 0, kv.Bucket(1))
	})
}
