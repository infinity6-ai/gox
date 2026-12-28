package flowztkreconfig

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

var (
	_ flowz.Pipe[any]  = (*reconfigPipe[any])(nil)
	_ flowz.Split[any] = (*reconfigSplit[any])(nil)
	_ element.Sizer    = (*reconfigSplit[any])(nil)
)

// SplitConfig specifies split-scoped configuration overrides.
type SplitConfig struct {
	// ElementTotal specifies element count override for this split, or empty optional to preserve upstream.
	ElementTotal optionalz.Optional[int]
}

// Options configures the Reconfig stage.
type Options struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted, defaults to "reconfig(<upstream>)".
	Name string

	// SplitTotal specifies total split count override, or empty optional to preserve upstream.
	SplitTotal optionalz.Optional[int]

	// SplitsOrdered specifies split ordering constraint override, or empty optional to preserve upstream.
	SplitsOrdered optionalz.Optional[bool]

	// ElementsOrdered specifies element ordering constraint override, or empty optional to preserve upstream.
	ElementsOrdered optionalz.Optional[bool]

	// BeforeSplit dynamically produces split configuration overrides as splits are read.
	// When nil and ElementsOrdered is unset, splits pass through directly from upstream without wrapping overhead.
	BeforeSplit func(ctx context.Context, pipe flowz.PipeInfo, split flowz.SplitInfo) SplitConfig
}

// New creates a reconfigured Pipe wrapping in with the provided options.
func New[T any](in flowz.Pipe[T], opts Options) flowz.Pipe[T] {
	return Reconfig(in, opts)
}

// Reconfig creates a reconfigured Pipe wrapping in with the provided options.
func Reconfig[T any](in flowz.Pipe[T], opts Options) flowz.Pipe[T] {
	return &reconfigPipe[T]{
		in:   in,
		opts: opts,
	}
}

type reconfigPipe[T any] struct {
	in      flowz.Pipe[T]
	opts    Options
	metrics metric.AtomicMetrics
}

func (p *reconfigPipe[T]) GetName() string {
	if p.opts.Name != "" {
		return p.opts.Name
	}
	return fmt.Sprintf("reconfig(%s)", p.in.GetName())
}

func (p *reconfigPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	if p.opts.SplitTotal.IsPresent() {
		return p.opts.SplitTotal
	}
	return p.in.GetSplitTotal()
}

func (p *reconfigPipe[T]) IsSplitsOrdered() bool {
	if p.opts.SplitsOrdered.IsPresent() {
		return p.opts.SplitsOrdered.Must()
	}
	return p.in.IsSplitsOrdered()
}

func (p *reconfigPipe[T]) IsElementsOrdered() bool {
	if p.opts.ElementsOrdered.IsPresent() {
		return p.opts.ElementsOrdered.Must()
	}
	return p.in.IsElementsOrdered()
}

func (p *reconfigPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *reconfigPipe[T]) IsReadyNewSplits() int {
	return p.in.IsReadyNewSplits()
}

func (p *reconfigPipe[T]) IsReadyToRead() int {
	return p.in.IsReadyToRead()
}

func (p *reconfigPipe[T]) IsFull() bool {
	return p.in.IsFull()
}

func (p *reconfigPipe[T]) needsSplitWrap() bool {
	return p.opts.BeforeSplit != nil || p.opts.ElementsOrdered.IsPresent()
}

func (p *reconfigPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	// Zero-allocation fast-path when no split wrapping is required
	if !p.needsSplitWrap() {
		n, err := p.in.ReadSplits(ctx, dst)
		if err != nil && err != io.EOF {
			return n, fmt.Errorf("reconfig pipe read upstream: %w", err)
		}
		if n > 0 {
			p.metrics.ElementsIn.Add(int64(n))
			p.metrics.ElementsOut.Add(int64(n))
		}
		return n, err
	}

	inSplits := make([]flowz.Split[T], len(dst))
	n, inErr := p.in.ReadSplits(ctx, inSplits)
	if inErr != nil && inErr != io.EOF {
		return 0, fmt.Errorf("reconfig pipe read upstream: %w", inErr)
	}

	for i := 0; i < n; i++ {
		var cfg SplitConfig
		if p.opts.BeforeSplit != nil {
			cfg = p.opts.BeforeSplit(ctx, p, inSplits[i])
		}
		dst[i] = &reconfigSplit[T]{
			pipe:   p,
			sp:     inSplits[i],
			config: cfg,
		}
		p.metrics.ElementsIn.Add(1)
		p.metrics.ElementsOut.Add(1)
	}

	return n, inErr
}

type reconfigSplit[T any] struct {
	pipe   flowz.PipeInfo
	sp     flowz.Split[T]
	config SplitConfig
}

func (s *reconfigSplit[T]) ElementTotal() optionalz.Optional[int] {
	if s.config.ElementTotal.IsPresent() {
		return s.config.ElementTotal
	}
	return s.sp.ElementTotal()
}

func (s *reconfigSplit[T]) IsOrdered() bool {
	return s.pipe.IsElementsOrdered()
}

func (s *reconfigSplit[T]) Read(ctx context.Context, out []T, max int) (int, error) {
	n, err := s.sp.Read(ctx, out, max)
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("reconfig split read: %w", err)
	}
	return n, err
}

func (s *reconfigSplit[T]) Peek(ctx context.Context, dst []T) (int, error) {
	n, err := s.sp.Peek(ctx, dst)
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("reconfig split peek: %w", err)
	}
	return n, err
}

func (s *reconfigSplit[T]) Close() error {
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("reconfig split close: %w", err)
	}
	return nil
}

func (s *reconfigSplit[T]) ByteSize() int {
	if sizer, ok := s.sp.(element.Sizer); ok {
		return sizer.ByteSize()
	}
	return -1
}
