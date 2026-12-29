package flowztkmsgz

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/validation/checker"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
	"github.com/infinity6-ai/gox/msgz/msgz"
)

// AckOptions configures the Ack stage.
type AckOptions struct {
	MaxConcurrency flowz.Concurrency
	BatchSize      int
	ClosePuller    bool
}

// ackTask receives ack IDs from an input pipe and acks them using msgz.Puller.
type ackTask struct {
	task.Base
	puller         msgz.Puller
	inPipe         flowz.Pipe[string]
	maxConcurrency flowz.Concurrency
	batchSize      int
	closePuller    bool

	totalAcked atomic.Int64
}

// Ack creates an active task that reads ack IDs from the in pipe and acks them.
func Ack(ctx context.Context, puller msgz.Puller, in flowz.Pipe[string], opts AckOptions) (task.Task, error) {
	checker.NotNil(puller, "puller")

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}

	t := &ackTask{
		puller:         puller,
		inPipe:         in,
		maxConcurrency: opts.MaxConcurrency,
		batchSize:      batchSize,
		closePuller:    opts.ClosePuller,
	}

	if t.maxConcurrency.IsNull() {
		t.maxConcurrency = 1
	}

	return t, nil
}

func (t *ackTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.inPipe == nil {
		return 0
	}

	active := t.ActiveRoutines()
	ready := t.inPipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := t.inPipe.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1 // Claim EOF worker
		}
		return 0
	}

	target := t.maxConcurrency.Get(1, ready)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *ackTask) RunOne(ctx context.Context) error {
	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[string]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("ack read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	buf := make([]string, t.batchSize)
	for {
		readCount, rErr := split.Read(ctx, buf, len(buf))
		if readCount > 0 {
			ids := make([]string, readCount)
			copy(ids, buf[:readCount])
			t.puller.Ack(ctx, &msgz.Ids{Ids: ids})
			t.totalAcked.Add(int64(readCount))
		}

		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("ack read split elements: %w", rErr)
		}
	}

	return err
}

func (t *ackTask) RunFinalize(ctx context.Context) error {
	if t.closePuller {
		if err := t.puller.Close(); err != nil {
			return fmt.Errorf("ack close puller: %w", err)
		}
	}
	return nil
}

func (t *ackTask) StageSnapshot() metric.StageSnapshot {
	snap := t.inPipe.GetMetrics()
	snap.ElementsIn = t.totalAcked.Load()
	return metric.NewStageSnapshot("ack", snap)
}
