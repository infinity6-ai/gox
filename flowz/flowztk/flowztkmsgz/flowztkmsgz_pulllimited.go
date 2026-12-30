package flowztkmsgz

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/infinity6-ai/gox/commonz/validation/checker"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/infinity6-ai/gox/msgz/msgz"
)

// PullOptions configures the PullLimited stage.
type PullOptions struct {
	Sub            string
	Limit          int
	HardLimit      time.Time
	MaxConcurrency flowz.Concurrency
	BatchSize      int
	BufferMinBytes int64
	BufferMaxBytes int64
	PullOptions    msgz.PullOptions
	ClosePuller    bool
}

// pullLimitedTask pulls messages from a msgz.Puller and pushes them into a Pipe.
type pullLimitedTask struct {
	task.Base
	puller         msgz.Puller
	sub            string
	limit          int
	hardLimit      time.Time
	opts           msgz.PullOptions
	closePuller    bool
	writer         flowz.PipeWriter[*msgz.ManagedMessage]
	maxConcurrency flowz.Concurrency

	totalPulled atomic.Int64
	stopped     atomic.Bool
}

// PullLimited creates an active task that pulls up to opts.Limit messages from a msgz.Puller.
// If opts.HardLimit is set and reached, the task gracefully stops polling and closes the pipe (io.EOF).
func PullLimited(ctx context.Context, puller msgz.Puller, opts PullOptions) (task.Task, flowz.Pipe[*msgz.ManagedMessage], error) {
	checker.NotNil(puller, "puller")
	checker.StrNotEmpty(opts.Sub, "Sub")
	checker.Greater(opts.Limit, 0, "Limit")

	minBytes := opts.BufferMinBytes
	if minBytes <= 0 {
		minBytes = 64 * 1024
	}
	maxBytes := opts.BufferMaxBytes
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}

	pw := flowz.NewPipe[*msgz.ManagedMessage](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	t := &pullLimitedTask{
		puller:         puller,
		sub:            opts.Sub,
		limit:          opts.Limit,
		hardLimit:      opts.HardLimit,
		opts:           opts.PullOptions,
		closePuller:    opts.ClosePuller,
		writer:         pw,
		maxConcurrency: opts.MaxConcurrency,
	}

	if t.maxConcurrency.IsNull() {
		t.maxConcurrency = 1
	}

	return t, pw.GetPipe(), nil
}

func (t *pullLimitedTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.writer.IsFull() {
		return 0
	}
	// If stopped or hard limit reached, claim 1 worker to execute RunOne, return io.EOF, and finalize cleanly.
	if t.stopped.Load() || (!t.hardLimit.IsZero() && time.Now().After(t.hardLimit)) {
		if t.ActiveRoutines() == 0 {
			return 1
		}
		return 0
	}

	target := t.maxConcurrency.Get(1, 10)
	demand := target - t.ActiveRoutines()
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *pullLimitedTask) RunOne(ctx context.Context) error {
	if t.stopped.Load() {
		return io.EOF
	}

	if !t.hardLimit.IsZero() && time.Now().After(t.hardLimit) {
		t.stopped.Store(true)
		return io.EOF
	}

	// Calculate how many we still need
	pulledSoFar := t.totalPulled.Load()
	if pulledSoFar >= int64(t.limit) {
		t.stopped.Store(true)
		return io.EOF
	}

	s := t.limit - int(pulledSoFar)
	if s > 100 {
		s = 100
	}

	msgs := t.puller.Pull(ctx, t.sub, s, t.opts)
	if len(msgs.Messages) == 0 {
		t.stopped.Store(true)
		return io.EOF
	}

	newTotal := t.totalPulled.Add(int64(len(msgs.Messages)))

	sp := flowz.NewSliceSplit(msgs.Messages, false)
	if _, err := t.writer.SendSplits(ctx, []flowz.Split[*msgz.ManagedMessage]{sp}); err != nil {
		return fmt.Errorf("pull limited send splits: %w", err)
	}

	if newTotal >= int64(t.limit) {
		t.stopped.Store(true)
		return io.EOF
	}

	if !t.hardLimit.IsZero() && time.Now().After(t.hardLimit) {
		t.stopped.Store(true)
		return io.EOF
	}

	return nil
}

func (t *pullLimitedTask) RunFinalize(ctx context.Context) error {
	var closeErrs []error
	if err := t.writer.Close(); err != nil {
		closeErrs = append(closeErrs, fmt.Errorf("pull limited close writer: %w", err))
	}
	if t.closePuller {
		if err := t.puller.Close(); err != nil {
			closeErrs = append(closeErrs, fmt.Errorf("pull limited close puller: %w", err))
		}
	}
	if len(closeErrs) > 0 {
		return fmt.Errorf("pull limited finalize errors: %v", closeErrs)
	}
	return nil
}

func (t *pullLimitedTask) StageSnapshot() metric.StageSnapshot {
	snap := t.writer.GetPipe().GetMetrics()
	snap.ElementsOut = t.totalPulled.Load()
	return metric.NewStageSnapshot("pull_limited", snap)
}
