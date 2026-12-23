// Package flowztkcluster provides active runnable tasks delegating pipeline splits to remote HTTP/2 cluster workers.
package flowztkcluster

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/internal/clusterframe"
	"github.com/infinity6-ai/gox/flowz/task"
)

// TaskOptions configures a ClusterTask client stage.
type TaskOptions struct {
	// WorkerURL is the endpoint of the remote worker service (e.g. "https://worker.run.app" or test server URL).
	WorkerURL string

	// MaxConcurrency limits how many concurrent remote HTTP/2 split streams can be active.
	// A value <= 0 represents unconstrained concurrency (scaling up to available scheduler routines).
	MaxConcurrency flowz.Concurrency

	// HTTPClient is an optional custom HTTP client (e.g. configured with HTTP/2 transport).
	HTTPClient *http.Client

	// BufferOptions configures the output pipe byte bounds.
	BufferOptions flowz.BufferOptions
}

// ClusterTask delegates pipeline execution of splits to a remote worker service over HTTP/2.
// It satisfies task.Task for execution within scheduler.Scheduler.
type ClusterTask[In, Out any] struct {
	task.Base
	taskName       string
	inPipe         flowz.Pipe[In]
	workerURL      string
	maxConcurrency flowz.Concurrency
	httpClient     *http.Client
	outWriter      flowz.PipeWriter[Out]
	outPipe        flowz.Pipe[Out]
	inCodec        element.Codec[In]
	outCodec       element.Codec[Out]
	closeOnce      sync.Once
}

// NewTask creates a new ClusterTask that streams splits from inPipe to remote workerURL.
func NewTask[In, Out any](taskName string, inPipe flowz.Pipe[In], opts TaskOptions) *ClusterTask[In, Out] {
	client := opts.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}

	bufOpts := opts.BufferOptions
	if bufOpts.MinBytes <= 0 {
		bufOpts.MinBytes = 64 * 1024
	}
	if bufOpts.MaxBytes <= 0 {
		bufOpts.MaxBytes = 10 * 1024 * 1024
	}

	pw := flowz.NewPipe[Out](bufOpts)

	return &ClusterTask[In, Out]{
		taskName:       taskName,
		inPipe:         inPipe,
		workerURL:      opts.WorkerURL,
		maxConcurrency: opts.MaxConcurrency,
		httpClient:     client,
		outWriter:      pw,
		outPipe:        pw.Pipe(),
		inCodec:        element.DefaultCodec[In](),
		outCodec:       element.DefaultCodec[Out](),
	}
}

// OutPipe returns the downstream read-only Pipe containing results produced by remote workers.
func (c *ClusterTask[In, Out]) OutPipe() flowz.Pipe[Out] {
	return c.outPipe
}

// RoutineDemand advertises worker capacity demand to the scheduler.
func (c *ClusterTask[In, Out]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || c.inPipe == nil || c.outWriter.IsFull() {
		return 0
	}

	active := c.ActiveRoutines()
	if readyAware, ok := c.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := c.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Request 1 worker to consume EOF
			}
			return 0
		}
		target := c.maxConcurrency.Get(1, ready)
		demand := target - active
		if demand < 0 {
			return 0
		}
		return demand
	}

	target := c.maxConcurrency.Get(1, 1)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

// RunOne claims a split, sends it to remote worker over HTTP/2, and streams back responses.
func (c *ClusterTask[In, Out]) RunOne(ctx context.Context) error {
	if c.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[In]
	n, err := c.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("cluster read input splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	if sErr := c.invokeRemoteSplit(ctx, split); sErr != nil {
		return fmt.Errorf("cluster remote split execution: %w", sErr)
	}

	return err
}

func (c *ClusterTask[In, Out]) invokeRemoteSplit(ctx context.Context, split flowz.Split[In]) error {
	pr, pw := io.Pipe()

	go func() {
		defer pw.Close()
		buf := make([]In, 100)
		for {
			nr, rErr := split.Read(ctx, buf)
			for i := 0; i < nr; i++ {
				data, eErr := c.inCodec.Encode(buf[i], nil)
				if eErr != nil {
					pw.CloseWithError(fmt.Errorf("cluster encode input item: %w", eErr))
					return
				}
				if wErr := clusterframe.WriteFrame(pw, data); wErr != nil {
					pw.CloseWithError(fmt.Errorf("cluster write frame: %w", wErr))
					return
				}
			}
			if rErr == io.EOF {
				break
			}
			if rErr != nil {
				pw.CloseWithError(fmt.Errorf("cluster read split items: %w", rErr))
				return
			}
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.workerURL, pr)
	if err != nil {
		pr.Close()
		return fmt.Errorf("cluster create request: %w", err)
	}
	req.Header.Set("X-Flowz-Task", c.taskName)
	req.Header.Set("Content-Type", "application/octet-stream")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("cluster do request to %s: %w", c.workerURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("cluster worker returned status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var outItems []Out
	for {
		data, fErr := clusterframe.ReadFrame(resp.Body)
		if fErr == io.EOF {
			break
		}
		if fErr != nil {
			return fmt.Errorf("cluster read response frame: %w", fErr)
		}
		val, dErr := c.outCodec.Decode(data)
		if dErr != nil {
			return fmt.Errorf("cluster decode response item: %w", dErr)
		}
		outItems = append(outItems, val)
	}

	if len(outItems) > 0 {
		outSplit := flowz.NewSliceSplit(outItems, true)
		if _, sErr := c.outWriter.SendSplits(ctx, []flowz.Split[Out]{outSplit}); sErr != nil {
			return fmt.Errorf("cluster send output split: %w", sErr)
		}
	}

	return nil
}

// RunFinalize explicitly closes the downstream writer. Invoked once by the Scheduler.
func (c *ClusterTask[In, Out]) RunFinalize(ctx context.Context) error {
	c.closeOnce.Do(func() {
		c.outWriter.Close()
	})
	return nil
}
