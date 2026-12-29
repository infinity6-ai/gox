package retryz

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"
)

// Options configures retry and polling behavior.
type Options struct {
	MaxAttempts  int           // 0 = infinite until ctx cancelled
	InitialDelay time.Duration // Base delay before first retry
	MaxDelay     time.Duration // Maximum backoff ceiling
	Multiplier   float64       // Exponential multiplier (default: 2.0)
	Jitter       bool          // Whether to randomize delay
}

// ErrMaxAttemptsExceeded is returned by Poll when max attempts is reached without success.
var ErrMaxAttemptsExceeded = errors.New("retryz: max attempts exceeded")

// Do executes fn with exponential backoff until it returns nil or ctx is cancelled.
func Do(ctx context.Context, opts Options, fn func(attempt int) error) error {
	initial, maxDelay, mult := normalizeOptions(opts)

	currentDelay := initial
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("retryz do context: %w", err)
		}

		err := fn(attempt)
		if err == nil {
			return nil
		}

		if opts.MaxAttempts > 0 && attempt >= opts.MaxAttempts {
			return fmt.Errorf("retryz max attempts exceeded: %w", err)
		}

		sleepDuration := calculateDelay(currentDelay, maxDelay, opts.Jitter)
		if sleepErr := sleepWithContext(ctx, sleepDuration); sleepErr != nil {
			return fmt.Errorf("retryz do sleep: %w", sleepErr)
		}

		currentDelay = time.Duration(float64(currentDelay) * mult)
		if currentDelay > maxDelay {
			currentDelay = maxDelay
		}
	}
}

// Poll repeatedly checks condition with backoff until it returns (true, nil), an error, or ctx is cancelled.
func Poll(ctx context.Context, opts Options, check func(attempt int) (bool, error)) error {
	initial, maxDelay, mult := normalizeOptions(opts)

	currentDelay := initial
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("retryz poll context: %w", err)
		}

		ok, err := check(attempt)
		if err != nil {
			return fmt.Errorf("retryz poll check: %w", err)
		}
		if ok {
			return nil
		}

		if opts.MaxAttempts > 0 && attempt >= opts.MaxAttempts {
			return ErrMaxAttemptsExceeded
		}

		sleepDuration := calculateDelay(currentDelay, maxDelay, opts.Jitter)
		if sleepErr := sleepWithContext(ctx, sleepDuration); sleepErr != nil {
			return fmt.Errorf("retryz poll sleep: %w", sleepErr)
		}

		currentDelay = time.Duration(float64(currentDelay) * mult)
		if currentDelay > maxDelay {
			currentDelay = maxDelay
		}
	}
}

func normalizeOptions(opts Options) (time.Duration, time.Duration, float64) {
	initial := opts.InitialDelay
	if initial <= 0 {
		initial = 10 * time.Millisecond
	}
	maxDelay := opts.MaxDelay
	if maxDelay <= 0 {
		maxDelay = 1 * time.Second
	}
	if maxDelay < initial {
		maxDelay = initial
	}
	mult := opts.Multiplier
	if mult <= 1.0 {
		mult = 2.0
	}
	return initial, maxDelay, mult
}

func calculateDelay(current, maxDelay time.Duration, jitter bool) time.Duration {
	d := current
	if d > maxDelay {
		d = maxDelay
	}
	if jitter {
		factor := 0.75 + 0.5*rand.Float64() // 0.75x to 1.25x
		d = time.Duration(float64(d) * factor)
		if d > maxDelay {
			d = maxDelay
		}
	}
	return d
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return fmt.Errorf("retryz sleep cancelled: %w", ctx.Err())
	case <-timer.C:
		return nil
	}
}
