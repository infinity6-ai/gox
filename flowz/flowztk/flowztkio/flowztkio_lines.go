// Package flowztkio provides streaming I/O adapter tasks for flowz.
package flowztkio

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Lines streams lines of text from r as a pure pull-based Pipe[string] without background tasks or buffers.
func Lines(r io.Reader, batchSize int) flowz.Pipe[string] {
	if batchSize <= 0 {
		batchSize = 100
	}
	scanner := bufio.NewScanner(r)

	return genflowz.FromFunc("lines", func(ctx context.Context, out []string) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, fmt.Errorf("lines read context: %w", err)
		}
		n := 0
		max := min(len(out), batchSize)
		for n < max {
			if !scanner.Scan() {
				if err := scanner.Err(); err != nil {
					return n, fmt.Errorf("lines scan: %w", err)
				}
				if n > 0 {
					return n, io.EOF
				}
				return 0, io.EOF
			}
			out[n] = scanner.Text()
			n++
		}
		return n, nil
	})
}

// LineOptions configures the FromLines streaming task.
type LineOptions struct {
	// BatchSize sets the number of lines per Split emitted downstream. Defaults to 100 if <= 0.
	BatchSize int

	// BufferMinBytes sets the minimum initial memory allocated to the pipe buffer. Defaults to 64KB if <= 0.
	BufferMinBytes int64

	// BufferMaxBytes sets the maximum memory ceiling for the pipe buffer. Defaults to 2MB if <= 0.
	BufferMaxBytes int64
}

type lineScannerTask struct {
	task.Base
	scanner   *bufio.Scanner
	batchSize int
	writer    flowz.PipeWriter[string]
	linesRead atomic.Int64
}

// FromLines streams lines of text from r into a Pipe[string] using a cooperative task.
func FromLines(r io.Reader, opts LineOptions) (task.Task, flowz.Pipe[string]) {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}
	minBytes := opts.BufferMinBytes
	if minBytes <= 0 {
		minBytes = 64 * 1024
	}
	maxBytes := opts.BufferMaxBytes
	if maxBytes <= 0 {
		maxBytes = 2 * 1024 * 1024
	}

	pw := flowz.NewPipe[string](flowz.BufferOptions{
		MinBytes: minBytes,
		MaxBytes: maxBytes,
	})

	t := &lineScannerTask{
		scanner:   bufio.NewScanner(r),
		batchSize: batchSize,
		writer:    pw,
	}

	return t, pw.GetPipe()
}

func (t *lineScannerTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.writer.IsFull() {
		return 0
	}
	if t.ActiveRoutines() > 0 {
		return 0
	}
	return 1
}

func (t *lineScannerTask) RunOne(ctx context.Context) error {
	var scanErr error
	lines := make([]string, 0, t.batchSize)
	hitEnd := false

	for len(lines) < t.batchSize {
		if !t.scanner.Scan() {
			scanErr = t.scanner.Err()
			hitEnd = true
			break
		}
		lines = append(lines, t.scanner.Text())
	}

	if len(lines) > 0 {
		t.linesRead.Add(int64(len(lines)))
		sp := flowz.NewSliceSplit(lines, true)
		if _, err := t.writer.SendSplits(ctx, []flowz.Split[string]{sp}); err != nil {
			return fmt.Errorf("line scanner send split: %w", err)
		}
	}

	if hitEnd {
		if scanErr != nil {
			return fmt.Errorf("line scanner scan: %w", scanErr)
		}
		return io.EOF
	}

	return nil
}

func (t *lineScannerTask) RunFinalize(ctx context.Context) error {
	if err := t.writer.Close(); err != nil {
		return fmt.Errorf("line scanner close writer: %w", err)
	}
	return nil
}

func (t *lineScannerTask) StageSnapshot() metric.StageSnapshot {
	snap := t.writer.GetPipe().GetMetrics()
	snap.ElementsIn = t.linesRead.Load()
	return metric.NewStageSnapshot("line_scanner", snap)
}
