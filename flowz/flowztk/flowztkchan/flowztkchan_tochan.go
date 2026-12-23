// Package flowztkchan provides active runnable tasks forwarding pipe elements into native Go channels.
package flowztkchan

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/task"
)

// ToOptions configures the ToChanTask stage.
type ToOptions struct {
	// KeepOpen, if true, leaves ch open when the input Pipe reaches EOF.
	// By default (false), ch is closed after all elements have been delivered.
	KeepOpen bool

	// MaxConcurrency limits how many worker routines can drain splits in parallel into outCh.
	// Defaults to 1 if <= 0 to preserve strict FIFO element ordering into the Go channel.
	MaxConcurrency flowz.Concurrency

	// BatchSize specifies the buffer size used when reading elements from each split. Defaults to 256 if <= 0.
	BatchSize int
}

// ToChanOptions is an alias for ToOptions.
type ToChanOptions = ToOptions

// ToChanTask drains splits from inPipe and forwards their elements to outCh.
type ToChanTask[T any] struct {
	task.Base
	inPipe         flowz.Pipe[T]
	outCh          chan<- T
	keepOpen       bool
	maxConcurrency flowz.Concurrency
	batchSize      int
	closeOnce      sync.Once
}

// NewToChanTask constructs a ToChanTask draining inPipe into outCh.
func NewToChanTask[T any](in flowz.Pipe[T], outCh chan<- T, opts ToOptions) *ToChanTask[T] {
	concurrency := opts.MaxConcurrency
	if concurrency.IsNull() {
		concurrency = 1
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}
	return &ToChanTask[T]{
		inPipe:         in,
		outCh:          outCh,
		keepOpen:       opts.KeepOpen,
		maxConcurrency: concurrency,
		batchSize:      batchSize,
	}
}

// ToChan returns a task.Task that drains in into outCh.
func ToChan[T any](in flowz.Pipe[T], outCh chan<- T, opts ToOptions) *ToChanTask[T] {
	return NewToChanTask(in, outCh, opts)
}

// RoutineDemand advertises demand based on upstream readiness.
func (t *ToChanTask[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.inPipe == nil {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF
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

	target := t.maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// RunOne claims a single Split from the upstream pipe and pushes all its elements into ch.
func (t *ToChanTask[T]) RunOne(ctx context.Context) error {
	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[T]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("to-chan read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	buf := make([]T, t.batchSize)
	for {
		readCount, rErr := split.Read(ctx, buf)
		for i := 0; i < readCount; i++ {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case t.outCh <- buf[i]:
			}
		}

		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("to-chan read split elements: %w", rErr)
		}
	}

	return err
}

func (t *ToChanTask[T]) closeCh() {
	if !t.keepOpen {
		t.closeOnce.Do(func() {
			close(t.outCh)
		})
	}
}

// RunFinalize closes the channel if keepOpen is false. Invoked once by the Scheduler when done.
func (t *ToChanTask[T]) RunFinalize(ctx context.Context) error {
	t.closeCh()
	return nil
}

// Run executes RunOne in a loop until EOF or error.
func (t *ToChanTask[T]) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("to-chan run: %w", ctx.Err())
		default:
		}

		err := t.RunOne(ctx)
		if err == io.EOF {
			return t.RunFinalize(ctx)
		}
		if err != nil {
			return fmt.Errorf("to-chan run loop: %w", err)
		}
	}
}
