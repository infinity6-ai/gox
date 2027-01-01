package observer_test

import . "github.com/infinity6-ai/gox/flowz/core/observer"

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/core/metric"
	"github.com/stretchr/testify/require"
)

func TestUnitSpanLifecycle(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		stage := StageInfo{
			ID:         "resize_stage",
			Index:      1,
			Upstream:   []string{"source"},
			Downstream: []string{"sink"},
		}

		span := NewSpan("span_1", "root", SpanTypeSplit, stage)
		require.Equal(t, "span_1", span.ID())
		require.Equal(t, "root", span.ParentID().Must())
		require.Equal(t, SpanTypeSplit, span.Type())
		require.Equal(t, stage, span.Stage())
		require.False(t, span.StartTime().IsZero())
		require.True(t, span.EndTime().IsZero())

		span.SetAttr("format", "png")
		span.SetAttr("quality", 90)
		attrs := span.Attrs()
		require.Equal(t, "png", attrs["format"])
		require.Equal(t, 90, attrs["quality"])

		span.AddItems(100)
		span.AddBytes(2048)
		require.Equal(t, int64(100), span.Items())
		require.Equal(t, int64(2048), span.Bytes())

		expectedErr := errors.New("split failed")
		span.End(expectedErr)
		require.False(t, span.EndTime().IsZero())
		require.Equal(t, expectedErr, span.Err())
	}

	t.Run("span_creation_mutation_and_teardown", func(t *testing.T) {
		check(t, testScenario{
			name: "Lifecycle of localSpan",
		})
	})
}

func TestUnitObserverContextAccessors(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		require.Nil(t, GetSpan(ctx))
		require.Nil(t, GetSnapshot(ctx))

		stage := StageInfo{ID: "stage_0"}
		span := NewSpan("s1", "", SpanTypeStage, stage)
		ctxWithSpan := WithSpan(ctx, span)
		retrievedSpan := GetSpan(ctxWithSpan)
		require.NotNil(t, retrievedSpan)
		require.Equal(t, span.ID(), retrievedSpan.ID())

		snap := metric.NewPipelineSnapshot()
		ctxWithSnap := WithSnapshot(ctx, snap)
		retrievedSnap := GetSnapshot(ctxWithSnap)
		require.NotNil(t, retrievedSnap)
		require.Equal(t, snap, retrievedSnap)
	}

	t.Run("context_span_and_snapshot_binding", func(t *testing.T) {
		check(t, testScenario{
			name: "Context get and with accessors",
		})
	})
}

func TestUnitNoopObserver(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		obs := NoopObserver{}

		obs.OnSpanBegin(ctx, nil)
		obs.OnSpanEnd(ctx, nil)
		obs.OnRetry(ctx, RetryEntry{
			Timestamp: time.Now(),
			Stage:     StageInfo{ID: "s"},
			Attempt:   1,
			Max:       3,
		})
		obs.OnLog(ctx, LogEntry{
			Timestamp: time.Now(),
			Level:     LogLevelInfo,
			Message:   "test",
		})
		obs.OnTick(ctx, metric.NewPipelineSnapshot())
	}

	t.Run("noop_observer_handles_all_callbacks", func(t *testing.T) {
		check(t, testScenario{
			name: "NoopObserver execution",
		})
	})
}
