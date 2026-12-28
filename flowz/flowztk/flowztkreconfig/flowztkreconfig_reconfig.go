package flowztkreconfig

import (
	"context"
	"fmt"
	"io"
	"sync"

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

// PipeConfig specifies stage-wide configuration overrides.
type PipeConfig struct {
	// SplitTotal specifies total split count override, or empty optional to preserve upstream.
	SplitTotal optionalz.Optional[int]

	// SplitsOrdered specifies split ordering constraint override, or empty optional to preserve upstream.
	SplitsOrdered optionalz.Optional[bool]

	// ElementsOrdered specifies element ordering constraint override, or empty optional to preserve upstream.
	ElementsOrdered optionalz.Optional[bool]
}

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

	// Pipe provides static pipe configuration overrides.
	Pipe PipeConfig

	// Split provides static split configuration overrides.
	Split SplitConfig

	// BeforePipe dynamically produces pipe configuration overrides at stage initialization.
	// Dynamic overrides take precedence over static Pipe configuration for fields that are present.
	BeforePipe func(ctx context.Context, pipe flowz.PipeInfo) PipeConfig

	// BeforeSplit dynamically produces split configuration overrides as splits are read.
	// Dynamic overrides take precedence over static Split configuration for fields that are present.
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
	in         flowz.Pipe[T]
	opts       Options
	initOnce   sync.Once
	hasDynamic bool
	pipeConfig PipeConfig
	metrics    metric.AtomicMetrics
}

func (p *reconfigPipe[T]) ensurePipeConfig(ctx context.Context) {
	p.initOnce.Do(func() {
		if p.opts.BeforePipe != nil {
			if ctx == nil {
				ctx = context.Background()
			}
			p.pipeConfig = p.opts.BeforePipe(ctx, p.in)
			p.hasDynamic = true
		}
	})
}

func (p *reconfigPipe[T]) GetName() string {
	if p.opts.Name != "" {
		return p.opts.Name
	}
	return fmt.Sprintf("reconfig(%s)", p.in.GetName())
}

func (p *reconfigPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.ensurePipeConfig(nil)
	if p.hasDynamic && p.pipeConfig.SplitTotal.IsPresent() {
		return p.pipeConfig.SplitTotal
	}
	if p.opts.Pipe.SplitTotal.IsPresent() {
		return p.opts.Pipe.SplitTotal
	}
	return p.in.GetSplitTotal()
}

func (p *reconfigPipe[T]) IsSplitsOrdered() bool {
	p.ensurePipeConfig(nil)
	if p.hasDynamic && p.pipeConfig.SplitsOrdered.IsPresent() {
		return p.pipeConfig.SplitsOrdered.Must()
	}
	if p.opts.Pipe.SplitsOrdered.IsPresent() {
		return p.opts.Pipe.SplitsOrdered.Must()
	}
	return p.in.IsSplitsOrdered()
}

func (p *reconfigPipe[T]) IsElementsOrdered() bool {
	p.ensurePipeConfig(nil)
	if p.hasDynamic && p.pipeConfig.ElementsOrdered.IsPresent() {
		return p.pipeConfig.ElementsOrdered.Must()
	}
	if p.opts.Pipe.ElementsOrdered.IsPresent() {
		return p.opts.Pipe.ElementsOrdered.Must()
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

func (p *reconfigPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	p.ensurePipeConfig(ctx)

	inSplits := make([]flowz.Split[T], len(dst))
	n, inErr := p.in.ReadSplits(ctx, inSplits)
	if inErr != nil && inErr != io.EOF {
		return 0, fmt.Errorf("reconfig pipe read upstream: %w", inErr)
	}

	for i := 0; i < n; i++ {
		dst[i] = p.wrapSplit(ctx, inSplits[i])
		p.metrics.ElementsIn.Add(1)
		p.metrics.ElementsOut.Add(1)
	}

	return n, inErr
}

func (p *reconfigPipe[T]) wrapSplit(ctx context.Context, sp flowz.Split[T]) flowz.Split[T] {
	var cfg SplitConfig
	if p.opts.BeforeSplit != nil {
		cfg = p.opts.BeforeSplit(ctx, p, sp)
	}
	if !cfg.ElementTotal.IsPresent() && p.opts.Split.ElementTotal.IsPresent() {
		cfg.ElementTotal = p.opts.Split.ElementTotal
	}
	return &reconfigSplit[T]{
		pipe:   p,
		sp:     sp,
		config: cfg,
	}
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
