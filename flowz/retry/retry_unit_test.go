package retry_test

import . "github.com/infinity6-ai/gox/flowz/retry"

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var (
	errTransientTest = errors.New("transient error")
	errFatalTest     = errors.New("fatal poll error")
)

func TestUnitRetryDo(t *testing.T) {
	type testScenario struct {
		name          string
		opts          Options
		maxFails      int
		cancelTimeout time.Duration
		expectedErr   error
		expectedCalls int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		var cancel context.CancelFunc
		if s.cancelTimeout > 0 {
			ctx, cancel = context.WithTimeout(ctx, s.cancelTimeout)
			defer cancel()
		}

		var calls atomic.Int32

		err := Do(ctx, s.opts, func(attempt int) error {
			current := int(calls.Add(1))
			if current <= s.maxFails {
				return errTransientTest
			}
			return nil
		})

		if s.expectedErr != nil {
			require.Error(t, err)
			require.ErrorIs(t, err, s.expectedErr)
		} else {
			require.NoError(t, err)
		}

		if s.expectedCalls > 0 {
			require.Equal(t, int32(s.expectedCalls), calls.Load())
		}
	}

	t.Run("succeeds_on_first_attempt", func(t *testing.T) {
		check(t, testScenario{
			name: "Success immediately",
			opts: Options{
				MaxAttempts:  3,
				InitialDelay: 1 * time.Millisecond,
			},
			maxFails:      0,
			expectedCalls: 1,
			expectedErr:   nil,
		})
	})

	t.Run("succeeds_after_transient_retries", func(t *testing.T) {
		check(t, testScenario{
			name: "Success after 2 retries",
			opts: Options{
				MaxAttempts:  5,
				InitialDelay: 1 * time.Millisecond,
				Jitter:       true,
			},
			maxFails:      2,
			expectedCalls: 3,
			expectedErr:   nil,
		})
	})

	t.Run("returns_error_when_max_attempts_exhausted", func(t *testing.T) {
		check(t, testScenario{
			name: "Exhausts max attempts",
			opts: Options{
				MaxAttempts:  3,
				InitialDelay: 1 * time.Millisecond,
			},
			maxFails:      10,
			expectedCalls: 3,
			expectedErr:   errTransientTest,
		})
	})

	t.Run("aborts_cleanly_on_context_cancellation", func(t *testing.T) {
		check(t, testScenario{
			name: "Context cancelled",
			opts: Options{
				MaxAttempts:  10,
				InitialDelay: 100 * time.Millisecond,
			},
			maxFails:      10,
			cancelTimeout: 10 * time.Millisecond,
			expectedErr:   context.DeadlineExceeded,
		})
	})
}

func TestUnitRetryPoll(t *testing.T) {
	type testScenario struct {
		name          string
		opts          Options
		successOn     int
		errorOn       int
		cancelTimeout time.Duration
		expectedErr   error
		expectedCalls int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		var cancel context.CancelFunc
		if s.cancelTimeout > 0 {
			ctx, cancel = context.WithTimeout(ctx, s.cancelTimeout)
			defer cancel()
		}

		var calls atomic.Int32

		err := Poll(ctx, s.opts, func(attempt int) (bool, error) {
			current := int(calls.Add(1))
			if s.errorOn > 0 && current == s.errorOn {
				return false, errFatalTest
			}
			if s.successOn > 0 && current >= s.successOn {
				return true, nil
			}
			return false, nil
		})

		if s.expectedErr != nil {
			require.Error(t, err)
			require.ErrorIs(t, err, s.expectedErr)
		} else {
			require.NoError(t, err)
		}

		if s.expectedCalls > 0 {
			require.Equal(t, int32(s.expectedCalls), calls.Load())
		}
	}

	t.Run("succeeds_when_condition_met", func(t *testing.T) {
		check(t, testScenario{
			name: "Condition met on 3rd check",
			opts: Options{
				MaxAttempts:  5,
				InitialDelay: 1 * time.Millisecond,
			},
			successOn:     3,
			expectedCalls: 3,
			expectedErr:   nil,
		})
	})

	t.Run("aborts_immediately_on_check_error", func(t *testing.T) {
		check(t, testScenario{
			name: "Fatal error on 2nd check",
			opts: Options{
				MaxAttempts:  5,
				InitialDelay: 1 * time.Millisecond,
			},
			errorOn:       2,
			expectedCalls: 2,
			expectedErr:   errFatalTest,
		})
	})

	t.Run("returns_error_when_poll_max_attempts_reached", func(t *testing.T) {
		check(t, testScenario{
			name: "Max attempts reached",
			opts: Options{
				MaxAttempts:  3,
				InitialDelay: 1 * time.Millisecond,
			},
			successOn:     10,
			expectedCalls: 3,
			expectedErr:   ErrMaxAttemptsExceeded,
		})
	})

	t.Run("aborts_cleanly_on_poll_context_cancellation", func(t *testing.T) {
		check(t, testScenario{
			name: "Poll context cancelled",
			opts: Options{
				MaxAttempts:  10,
				InitialDelay: 100 * time.Millisecond,
			},
			successOn:     10,
			cancelTimeout: 10 * time.Millisecond,
			expectedErr:   context.DeadlineExceeded,
		})
	})
}
