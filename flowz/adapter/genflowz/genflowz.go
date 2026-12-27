package genflowz

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// PipeParams provides pipe-level context and active metadata to generator hooks.
type PipeParams struct {
	// Pipe exposes metadata of this generator pipe stage.
	Pipe flowz.PipeInfo
}

// PipeState encapsulates pipe-level context and shared stage runtime state P.
type PipeState[P any] struct {
	// Params provides read-only pipe identifiers and ordering metadata.
	Params PipeParams

	// State holds the stage-wide shared state initialized in BeginPipe.
	State P
}

// PipeConfig specifies stage-wide configuration overrides and state P returned by BeginPipe.
type PipeConfig[P any] struct {
	// SplitTotal specifies the total split count if known, or an empty optional if unknown.
	SplitTotal optionalz.Optional[int]

	// SplitsOrdered indicates whether splits emitted by this pipe maintain sequential ordering.
	SplitsOrdered bool

	// ElementsOrdered indicates whether elements within each split maintain sequential ordering.
	ElementsOrdered bool

	// State holds the initialized stage-wide state passed to all subsequent hooks.
	State P
}

// SplitState provides split-scoped context and pipe-scoped context.
type SplitState[S, P any] struct {
	// Pipe provides access to stage-wide metadata and shared state P.
	Pipe PipeState[P]

	// Split exposes metadata of the generator split being produced.
	Split flowz.SplitInfo

	// State holds the split-local state initialized in BeginSplits.
	State S
}

// SplitConfig specifies split-scoped configuration overrides and state S returned by BeginSplits.
type SplitConfig[S any] struct {
	// ElementTotal specifies the total element count for this split, or an empty optional if unknown.
	ElementTotal optionalz.Optional[int]

	// State holds the split-local state initialized for this split.
	State S
}

// Options configures the lazy pull-based generator pipe.
type Options[O, S, P any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If omitted or empty, an automatic name derived from the element type O is generated.
	Name string

	// BeginPipe initializes stage-wide configuration and shared state P when the pipe is first accessed.
	// If omitted, default configuration is used and P defaults to its zero value.
	BeginPipe func(ctx context.Context) (PipeConfig[P], error)

	// BeginSplits initializes per-split states and metadata for an incoming batch of splits.
	// If omitted, the pipe automatically generates a single split on first read and reaches EOF thereafter.
	BeginSplits func(ctx context.Context, state PipeState[P], out []SplitConfig[S]) (int, error)

	// EmitElements produces elements into out.
	// Returning io.EOF signals that elements for this split are exhausted.
	EmitElements func(ctx context.Context, state SplitState[S, P], out []O) (int, error)

	// EndSplit is an optional hook called when EmitElements returns io.EOF to flush trailing elements.
	// Returning io.EOF signals that all trailing elements have been flushed.
	EndSplit func(ctx context.Context, state SplitState[S, P], out []O) (int, error)

	// CloseSplit is an optional cleanup hook executed unconditionally when split processing finishes (in Split.Close).
	CloseSplit func(ctx context.Context, state SplitState[S, P])

	// ClosePipe is an optional cleanup hook executed unconditionally when all splits have closed after pipe EOF.
	ClosePipe func(ctx context.Context, state PipeState[P])

	// ReadyNewSplits optionally overrides IsReadyNewSplits calculation.
	// If omitted, defaults to:
	//   - 0 if pipe reached EOF or is closed
	//   - (SplitTotal - emittedSplits) if SplitTotal is known
	//   - 1 if still active
	ReadyNewSplits func(state PipeState[P]) int

	// ReadyToRead optionally overrides IsReadyToRead calculation.
	// If omitted, defaults to 0 on EOF, or 1 while active.
	ReadyToRead func(state PipeState[P]) int

	// IsFull optionally overrides IsFull calculation.
	// If omitted, defaults to false (pull generators do not hold internal buffers).
	IsFull func(state PipeState[P]) bool
}

// New creates a pull-based generator Pipe using the provided options.
func New[O, S, P any](opts Options[O, S, P]) flowz.Pipe[O] {
	return &genPipe[O, S, P]{
		opts: opts,
	}
}

// FromFunc creates a simple single-split generator Pipe that produces elements using fn.
func FromFunc[O any](name string, fn func(ctx context.Context, out []O) (int, error)) flowz.Pipe[O] {
	return New(Options[O, any, any]{
		Name: name,
		EmitElements: func(ctx context.Context, state SplitState[any, any], out []O) (int, error) {
			return fn(ctx, out)
		},
	})
}

// FromSource creates a generator Pipe that wraps a flowziospec.Source[O].
func FromSource[O any](name string, source flowziospec.Source[O]) flowz.Pipe[O] {
	return FromFunc(name, source)
}

type genPipe[O, S, P any] struct {
	mu            sync.Mutex
	opts          Options[O, S, P]
	initOnce      sync.Once
	initErr       error
	hasPipeConfig bool
	pipeConfig    PipeConfig[P]
	pipeState     P
	emittedSplits int
	activeSplits  int
	hitEOF        bool
	pipeClosed    bool
	metrics       metric.AtomicMetrics
}

func (p *genPipe[O, S, P]) ensureInit(ctx context.Context) {
	p.initOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		if p.opts.BeginPipe != nil {
			p.pipeConfig, p.initErr = p.opts.BeginPipe(ctx)
			if p.initErr == nil {
				p.hasPipeConfig = true
				p.pipeState = p.pipeConfig.State
			}
		}
	})
}

func (p *genPipe[O, S, P]) pipeStateLocked() PipeState[P] {
	return PipeState[P]{
		Params: PipeParams{
			Pipe: p,
		},
		State: p.pipeState,
	}
}

func (p *genPipe[O, S, P]) ReadSplits(ctx context.Context, dst []flowz.Split[O]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("genflowz read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.ensureInit(ctx)
	if p.initErr != nil {
		return 0, fmt.Errorf("genflowz pipe begin: %w", p.initErr)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hitEOF {
		if p.activeSplits <= 0 {
			p.closePipeLocked()
		}
		return 0, io.EOF
	}

	pipeState := p.pipeStateLocked()
	var n int
	var err error

	if p.opts.BeginSplits != nil {
		splitConfigs := make([]SplitConfig[S], len(dst))
		n, err = p.opts.BeginSplits(ctx, pipeState, splitConfigs)
		if err != nil && err != io.EOF {
			return 0, fmt.Errorf("genflowz begin splits: %w", err)
		}
		if n > 0 {
			for i := 0; i < n; i++ {
				dst[i] = newGenSplit(p.opts, pipeState, true, splitConfigs[i], p)
				p.emittedSplits++
				p.activeSplits++
			}
		}
		if err == io.EOF {
			p.hitEOF = true
		}
	} else {
		if p.emittedSplits == 0 {
			var zeroS S
			dst[0] = newGenSplit(p.opts, pipeState, false, SplitConfig[S]{State: zeroS}, p)
			p.emittedSplits++
			p.activeSplits++
			n = 1
			p.hitEOF = true
		} else {
			p.hitEOF = true
			err = io.EOF
		}
	}

	if p.hitEOF && p.activeSplits <= 0 {
		p.closePipeLocked()
	}

	return n, err
}

func (p *genPipe[O, S, P]) onSplitClosed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.activeSplits--
	if p.hitEOF && p.activeSplits <= 0 {
		p.closePipeLocked()
	}
}

func (p *genPipe[O, S, P]) closePipeLocked() {
	if !p.pipeClosed {
		p.pipeClosed = true
		if p.opts.ClosePipe != nil {
			p.opts.ClosePipe(context.Background(), p.pipeStateLocked())
		}
	}
}

func (p *genPipe[O, S, P]) GetName() string {
	if p.opts.Name != "" {
		return p.opts.Name
	}
	var zero O
	return fmt.Sprintf("genflowz[%T]", zero)
}

func (p *genPipe[O, S, P]) GetSplitTotal() optionalz.Optional[int] {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hitEOF {
		return optionalz.Present(0)
	}
	if p.hasPipeConfig && p.pipeConfig.SplitTotal.IsPresent() {
		rem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		if rem < 0 {
			rem = 0
		}
		return optionalz.Present(rem)
	}
	if p.opts.BeginSplits == nil {
		if p.emittedSplits == 0 {
			return optionalz.Present(1)
		}
		return optionalz.Present(0)
	}
	return optionalz.Empty[int]()
}

func (p *genPipe[O, S, P]) IsSplitsOrdered() bool {
	p.ensureInit(context.Background())
	if p.hasPipeConfig {
		return p.pipeConfig.SplitsOrdered
	}
	return true
}

func (p *genPipe[O, S, P]) IsElementsOrdered() bool {
	p.ensureInit(context.Background())
	if p.hasPipeConfig {
		return p.pipeConfig.ElementsOrdered
	}
	return true
}

func (p *genPipe[O, S, P]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *genPipe[O, S, P]) IsReadyNewSplits() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hitEOF || p.pipeClosed {
		return 0
	}

	if p.opts.ReadyNewSplits != nil {
		return p.opts.ReadyNewSplits(p.pipeStateLocked())
	}

	if p.hasPipeConfig && p.pipeConfig.SplitTotal.IsPresent() {
		rem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		if rem < 0 {
			rem = 0
		}
		return rem
	}

	return 1
}

func (p *genPipe[O, S, P]) IsReadyToRead() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hitEOF || p.pipeClosed {
		return 0
	}

	if p.opts.ReadyToRead != nil {
		return p.opts.ReadyToRead(p.pipeStateLocked())
	}

	return 1
}

func (p *genPipe[O, S, P]) IsFull() bool {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.opts.IsFull != nil {
		return p.opts.IsFull(p.pipeStateLocked())
	}

	return false
}

type genSplit[O, S, P any] struct {
	flowz.MemoryFetcher[O]
	opts           Options[O, S, P]
	pipeState      PipeState[P]
	hasSplitConfig bool
	splitConfig    SplitConfig[S]
	pipe           *genPipe[O, S, P]
	mu             sync.Mutex
	elementsEOF    bool
	ended          bool
	closed         bool
}

func newGenSplit[O, S, P any](
	opts Options[O, S, P],
	pipeState PipeState[P],
	hasSplitConfig bool,
	splitConfig SplitConfig[S],
	pipe *genPipe[O, S, P],
) flowz.Split[O] {
	s := &genSplit[O, S, P]{
		opts:           opts,
		pipeState:      pipeState,
		hasSplitConfig: hasSplitConfig,
		splitConfig:    splitConfig,
		pipe:           pipe,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

func (s *genSplit[O, S, P]) fetch(ctx context.Context, out []O, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("gen split context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: gen split fetch max exceeds out slice length")
	}

	written := 0

	for written < max {
		// 1. Emit elements while generator is active
		if !s.elementsEOF && s.opts.EmitElements != nil {
			rem := max - written
			var chunk []O
			if out != nil {
				chunk = out[written : written+rem]
			} else {
				chunk = make([]O, rem)
			}

			state := SplitState[S, P]{
				Pipe:  s.pipeState,
				Split: s,
				State: s.splitConfig.State,
			}

			n, err := s.opts.EmitElements(ctx, state, chunk)
			if n > 0 {
				written += n
				if s.pipe != nil {
					s.pipe.metrics.ElementsOut.Add(int64(n))
					var zero O
					sz := element.SizeOf(zero)
					if sz > 0 {
						s.pipe.metrics.BytesOut.Add(int64(n * sz))
					}
				}
			}
			if err == io.EOF {
				s.elementsEOF = true
			} else if err != nil {
				return written, fmt.Errorf("gen split emit elements: %w", err)
			}
			if n > 0 {
				continue
			}
			if n == 0 && err == nil {
				break
			}
		} else if s.opts.EmitElements == nil {
			s.elementsEOF = true
		}

		// 2. Elements are EOF: flush trailing elements via EndSplit once
		if s.elementsEOF && !s.ended {
			if s.opts.EndSplit != nil {
				rem := max - written
				var chunk []O
				if out != nil {
					chunk = out[written : written+rem]
				} else {
					chunk = make([]O, rem)
				}

				state := SplitState[S, P]{
					Pipe:  s.pipeState,
					Split: s,
					State: s.splitConfig.State,
				}

				n, err := s.opts.EndSplit(ctx, state, chunk)
				if n > 0 {
					written += n
					if s.pipe != nil {
						s.pipe.metrics.ElementsOut.Add(int64(n))
						var zero O
						sz := element.SizeOf(zero)
						if sz > 0 {
							s.pipe.metrics.BytesOut.Add(int64(n * sz))
						}
					}
				}
				if err == io.EOF {
					s.ended = true
				} else if err != nil {
					return written, fmt.Errorf("gen split end split: %w", err)
				}
				if n > 0 {
					continue
				}
				if n == 0 && err == nil {
					break
				}
			}
			s.ended = true
		}

		// 3. Both EmitElements and EndSplit are exhausted
		if s.elementsEOF && s.ended {
			return written, io.EOF
		}
	}

	return written, nil
}

func (s *genSplit[O, S, P]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	if s.opts.CloseSplit != nil {
		s.opts.CloseSplit(context.Background(), SplitState[S, P]{
			Pipe:  s.pipeState,
			Split: s,
			State: s.splitConfig.State,
		})
	}
	if s.pipe != nil {
		s.pipe.onSplitClosed()
	}
	return nil
}

func (s *genSplit[O, S, P]) ElementTotal() optionalz.Optional[int] {
	if s.hasSplitConfig && s.splitConfig.ElementTotal.IsPresent() {
		return s.splitConfig.ElementTotal
	}
	return optionalz.Empty[int]()
}

func (s *genSplit[O, S, P]) IsOrdered() bool {
	if s.pipeState.Params.Pipe != nil {
		return s.pipeState.Params.Pipe.IsElementsOrdered()
	}
	return true
}

func (s *genSplit[O, S, P]) ByteSize() int {
	var zero O
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize()
	return bufBytes + 64*sz
}
