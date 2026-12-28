package flowztkmergesplit

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

var (
	_ flowz.Pipe[any]       = (*SinglePipe[any])(nil)
	_ flowz.ReadinessAware  = (*SinglePipe[any])(nil)
	_ flowz.Split[any]      = (*singleSplit[any])(nil)
)

// Options configures the Single merge split operator.
type Options struct {
	// Name specifies an optional human-readable stage identifier.
	Name string
}

// Single merges all splits across all input pipes sequentially into a single Pipe with exactly one Split.
func Single[T any](inputs ...flowz.Pipe[T]) flowz.Pipe[T] {
	return SingleWithOptions(inputs, Options{})
}

// SingleWithOptions merges all splits across all inputs sequentially into a single Pipe with exactly one Split using opts.
func SingleWithOptions[T any](inputs []flowz.Pipe[T], opts Options) flowz.Pipe[T] {
	copied := make([]flowz.Pipe[T], len(inputs))
	copy(copied, inputs)

	return &SinglePipe[T]{
		name:   opts.Name,
		inputs: copied,
	}
}

// SinglePipe is a Pipe that emits exactly one Split combining all splits from its input pipes sequentially.
type SinglePipe[T any] struct {
	mu           sync.Mutex
	name         string
	inputs       []flowz.Pipe[T]
	splitEmitted bool
	metrics      metric.AtomicMetrics
}

func (p *SinglePipe[T]) GetName() string {
	if p.name != "" {
		return p.name
	}
	return "mergesplit_single"
}

func (p *SinglePipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.splitEmitted {
		return optionalz.Present(0)
	}
	return optionalz.Present(1)
}

// IsSplitsOrdered reports true only if exactly one pipe was provided and its IsSplitsOrdered is true.
func (p *SinglePipe[T]) IsSplitsOrdered() bool {
	return len(p.inputs) == 1 && p.inputs[0].IsSplitsOrdered()
}

// IsSplitsStatic reports true if all input pipes have IsSplitsStatic true (or if no pipes were provided).
func (p *SinglePipe[T]) IsSplitsStatic() bool {
	for _, in := range p.inputs {
		if !in.IsSplitsStatic() {
			return false
		}
	}
	return true
}

// IsElementsOrdered reports true if all input pipes have IsElementsOrdered true (or if no pipes were provided).
func (p *SinglePipe[T]) IsElementsOrdered() bool {
	for _, in := range p.inputs {
		if !in.IsElementsOrdered() {
			return false
		}
	}
	return true
}

func (p *SinglePipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("mergesplit single read splits: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.splitEmitted {
		return 0, io.EOF
	}

	p.splitEmitted = true
	dst[0] = newSingleSplit(p.inputs, p.IsElementsOrdered(), &p.metrics)
	p.metrics.ElementsOut.Add(1)
	return 1, nil
}

func (p *SinglePipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *SinglePipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.splitEmitted {
		return 0
	}
	return 1
}

func (p *SinglePipe[T]) IsReadyToRead() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	total := 0
	for _, in := range p.inputs {
		total += in.IsReadyToRead()
	}
	return total
}

func (p *SinglePipe[T]) IsFull() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, in := range p.inputs {
		if in.IsFull() {
			return true
		}
	}
	return false
}

type singleSplit[T any] struct {
	mu             sync.Mutex
	inputs         []flowz.Pipe[T]
	pipeIdx        int
	currentSplit   flowz.Split[T]
	currentPipeEOF bool
	ordered        bool
	closed         bool
	fetcher        flowz.MemoryFetcher[T]
	metrics        *metric.AtomicMetrics
}

func newSingleSplit[T any](inputs []flowz.Pipe[T], ordered bool, metrics *metric.AtomicMetrics) *singleSplit[T] {
	s := &singleSplit[T]{
		inputs:  inputs,
		ordered: ordered,
		metrics: metrics,
	}
	s.fetcher.FetchFn = s.fetch
	return s
}

func (s *singleSplit[T]) ElementTotal() optionalz.Optional[int] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.inputs) == 0 {
		return optionalz.Present(0)
	}
	return optionalz.Empty[int]()
}

func (s *singleSplit[T]) IsOrdered() bool {
	return s.ordered
}

func (s *singleSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.EOF
	}
	return s.fetcher.Read(ctx, out, max)
}

func (s *singleSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.EOF
	}
	return s.fetcher.Peek(ctx, dst)
}

func (s *singleSplit[T]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	if s.currentSplit != nil {
		err := s.currentSplit.Close()
		s.currentSplit = nil
		if err != nil {
			return fmt.Errorf("mergesplit close split: %w", err)
		}
	}
	return nil
}

func (s *singleSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("mergesplit fetch context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: mergesplit fetch max exceeds out length")
	}

	written := 0

	for written < max {
		if s.currentSplit == nil {
			if s.pipeIdx >= len(s.inputs) {
				if written > 0 {
					return written, io.EOF
				}
				return 0, io.EOF
			}

			if s.currentPipeEOF {
				s.pipeIdx++
				s.currentPipeEOF = false
				continue
			}

			var spBuf [1]flowz.Split[T]
			n, err := s.inputs[s.pipeIdx].ReadSplits(ctx, spBuf[:])
			if err == io.EOF {
				s.currentPipeEOF = true
			} else if err != nil {
				return written, fmt.Errorf("mergesplit read pipe %d: %w", s.pipeIdx, err)
			}

			if n == 0 {
				if s.currentPipeEOF {
					s.pipeIdx++
					s.currentPipeEOF = false
					continue
				}
				break
			}

			s.currentSplit = spBuf[0]
		}

		rem := max - written
		var chunk []T
		if out != nil {
			chunk = out[written:max]
		}

		n, err := s.currentSplit.Read(ctx, chunk, rem)
		if n > 0 {
			written += n
			if s.metrics != nil {
				s.metrics.ElementsOut.Add(int64(n))
			}
		}

		if err == io.EOF {
			_ = s.currentSplit.Close()
			s.currentSplit = nil
			continue
		}
		if err != nil {
			return written, fmt.Errorf("mergesplit read split: %w", err)
		}

		if n == 0 {
			break
		}
	}

	if written > 0 {
		return written, nil
	}

	if s.pipeIdx >= len(s.inputs) {
		return 0, io.EOF
	}

	return 0, nil
}
