package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitRuntimeFrom(t *testing.T) {
	type testScenario struct {
		name        string
		ctx         context.Context
		expectPanic bool
		panicMsg    string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		if s.expectPanic {
			require.PanicsWithValue(t, s.panicMsg, func() {
				_ = RuntimeFrom(s.ctx)
			})
			return
		}

		rt := RuntimeFrom(s.ctx)
		require.Equal(t, s.ctx, rt.Context())
	}

	t.Run("valid_context_creates_runtime", func(t *testing.T) {
		check(t, testScenario{
			name:        "valid context",
			ctx:         context.Background(),
			expectPanic: false,
		})
	})

	t.Run("nil_context_panics", func(t *testing.T) {
		check(t, testScenario{
			name:        "nil context panics",
			ctx:         nil,
			expectPanic: true,
			panicMsg:    "flowz: context cannot be nil",
		})
	})
}

func TestUnitRuntimeZeroValuePanic(t *testing.T) {
	var rt Runtime
	require.PanicsWithValue(t, "flowz: runtime context cannot be nil", func() {
		_ = rt.Context()
	})
}
