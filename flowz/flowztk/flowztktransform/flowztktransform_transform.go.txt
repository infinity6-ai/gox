package flowztktransform

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// New creates a pull-based transform Pipe wrapping in with the provided lifecycle options.
func New[I, O, S, P any](in flowz.Pipe[I], opts Options[I, O, S, P]) flowz.Pipe[O] {
	return &transformPipe[I, O, S, P]{
		in:   in,
		opts: opts,
	}
}

// Transform is an alias for New.
func Transform[I, O, S, P any](in flowz.Pipe[I], opts Options[I, O, S, P]) flowz.Pipe[O] {
	return New(in, opts)
}

type transformPipe[I, O, S, P any] struct {
	mu            sync.Mutex
	in            flowz.Pipe[I]
	opts          Options[I, O, S, P]
	initOnce      sync.Once
	initErr       error
	hasPipeConfig bool
	pipeConfig    PipeConfig[P]
	pipeState     P
	pipeClosed    bool
	metrics       metric.AtomicMetrics
}

func (p *transformPipe[I, O, S, P]) ReadSplits(ctx context.Context, dst []flowz.Split[O]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	p.initOnce.Do(func() {
		if p.opts.BeginPipe != nil {
			params := PipeParams{
				InputPipe:  p.in,
				OutputPipe: p,
			}
			p.pipeConfig, p.initErr = p.opts.BeginPipe(ctx, params)
			if p.initErr == nil {
				p.hasPipeConfig = true
				p.pipeState = p.pipeConfig.State
			}
		}
	})
	if p.initErr != nil {
		return 0, fmt.Errorf("transform pipe begin: %w", p.initErr)
	}

	inSplits := make([]flowz.Split[I], len(dst))
	n, inErr := p.in.ReadSplits(ctx, inSplits)
	if inErr != nil && inErr != io.EOF {
		return 0, fmt.Errorf("transform pipe read upstream: %w", inErr)
	}

	if n == 0 {
		if inErr == io.EOF {
			p.closePipe()
		}
		return 0, inErr
	}

	splitConfigs := make([]SplitConfig[S], n)
	pipeState := PipeState[P]{
		Params: PipeParams{
			InputPipe:  p.in,
			OutputPipe: p,
		},
		State: p.pipeState,
	}

	hasSplitConfig := false
	if p.opts.BeginSplits != nil {
		dfz := deferz.New(ctx)
		defer dfz.Close()
		for i := 0; i < n; i++ {
			dfz.AddCloserS(inSplits[i])
		}

		infos := make([]flowz.SplitInfo, n)
		for i := 0; i < n; i++ {
			infos[i] = inSplits[i]
		}
		_, err := p.opts.BeginSplits(ctx, pipeState, infos, splitConfigs)
		if err != nil {
			return 0, fmt.Errorf("transform pipe begin splits: %w", err)
		}
		dfz.Clean()
		hasSplitConfig = true
	}

	for i := 0; i < n; i++ {
		dst[i] = newTransformSplit(p, inSplits[i], p.opts, pipeState, hasSplitConfig, splitConfigs[i])
	}

	if inErr == io.EOF {
		p.closePipe()
	}

	return n, inErr
}

func (p *transformPipe[I, O, S, P]) closePipe() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.pipeClosed {
		p.pipeClosed = true
		if p.opts.ClosePipe != nil {
			p.opts.ClosePipe(context.Background(), PipeState[P]{
				Params: PipeParams{
					InputPipe:  p.in,
					OutputPipe: p,
				},
				State: p.pipeState,
			})
		}
	}
}

func (p *transformPipe[I, O, S, P]) GetName() string {
	if p.opts.Name != "" {
		return p.opts.Name
	}
	return fmt.Sprintf("transformv2(%s)", p.in.GetName())
}

func (p *transformPipe[I, O, S, P]) GetSplitTotal() optionalz.Optional[int] {
	if p.hasPipeConfig {
		if p.pipeConfig.SplitTotal.IsPresent() {
			return p.pipeConfig.SplitTotal
		}
		return optionalz.Empty[int]()
	}
	return p.in.GetSplitTotal()
}

func (p *transformPipe[I, O, S, P]) IsSplitsOrdered() bool {
	if p.hasPipeConfig {
		return p.pipeConfig.SplitsOrdered
	}
	return p.in.IsSplitsOrdered()
}

func (p *transformPipe[I, O, S, P]) IsSplitsStatic() bool {
	if p.hasPipeConfig && p.pipeConfig.SplitsStatic.IsPresent() {
		return p.pipeConfig.SplitsStatic.Must()
	}
	return p.in.IsSplitsStatic()
}

func (p *transformPipe[I, O, S, P]) IsElementsOrdered() bool {
	if p.hasPipeConfig {
		return p.pipeConfig.ElementsOrdered
	}
	return p.in.IsElementsOrdered()
}

func (p *transformPipe[I, O, S, P]) GetMetrics() metric.TelemetrySnapshot {
	snap := p.metrics.Snapshot()
	if snap.TotalElements == nil && p.in != nil {
		snap.TotalElements = p.in.GetMetrics().TotalElements
	}
	if snap.TotalWork == nil && p.in != nil {
		snap.TotalWork = p.in.GetMetrics().TotalWork
	}
	if p.in != nil {
		snap.Pipes = []metric.PipeSnapshot{
			flowz.InPipeSnapshot(p.in),
		}
	}
	if p.opts.Metrics != nil {
		snap = p.opts.Metrics(snap)
	}
	return snap
}

func (p *transformPipe[I, O, S, P]) IsReadyNewSplits() int {
	return p.in.IsReadyNewSplits()
}

func (p *transformPipe[I, O, S, P]) IsReadyToRead() int {
	return p.in.IsReadyToRead()
}

func (p *transformPipe[I, O, S, P]) IsFull() bool {
	return p.in.IsFull()
}

type transformSplit[I, O, S, P any] struct {
	flowz.MemoryFetcher[O]
	pipe           *transformPipe[I, O, S, P]
	sp             flowz.Split[I]
	opts           Options[I, O, S, P]
	pipeState      PipeState[P]
	hasSplitConfig bool
	splitConfig    SplitConfig[S]
	mu             sync.Mutex
	upstreamEOF    bool
	ended          bool
	closed         bool
}

func newTransformSplit[I, O, S, P any](
	pipe *transformPipe[I, O, S, P],
	sp flowz.Split[I],
	opts Options[I, O, S, P],
	pipeState PipeState[P],
	hasSplitConfig bool,
	splitConfig SplitConfig[S],
) flowz.Split[O] {
	s := &transformSplit[I, O, S, P]{
		pipe:           pipe,
		sp:             sp,
		opts:           opts,
		pipeState:      pipeState,
		hasSplitConfig: hasSplitConfig,
		splitConfig:    splitConfig,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

func (s *transformSplit[I, O, S, P]) fetch(ctx context.Context, out []O, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("transform split context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: transform split fetch max exceeds out slice length")
	}

	written := 0

	for written < max {
		// 1. Emit elements while upstream is not exhausted
		if !s.upstreamEOF && s.opts.EmitElements != nil {
			rem := max - written
			var chunk []O
			if out != nil {
				chunk = out[written : written+rem]
			} else {
				chunk = make([]O, rem)
			}

			fetchFn := func(ctx context.Context, dst []I, max int) (int, error) {
				n, err := s.sp.Read(ctx, dst, max)
				if n > 0 && s.pipe != nil {
					s.pipe.metrics.ElementsIn.Add(int64(n))
					var zero I
					sz := element.SizeOf(zero)
					if sz > 0 {
						s.pipe.metrics.BytesIn.Add(int64(n * sz))
					}
				}
				return n, err
			}

			state := SplitState[I, S, P]{
				Pipe:        s.pipeState,
				InputSplit:  s.sp,
				OutputSplit: s,
				Fetch:       fetchFn,
				State:       s.splitConfig.State,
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
				s.upstreamEOF = true
			} else if err != nil {
				return written, fmt.Errorf("transform split emit elements: %w", err)
			}
			if n > 0 {
				continue
			}
		} else if s.opts.EmitElements == nil {
			s.upstreamEOF = true
		}

		// 2. Upstream is EOF: flush trailing elements via EndSplit once
		if s.upstreamEOF && !s.ended {
			if s.opts.EndSplit != nil {
				rem := max - written
				var chunk []O
				if out != nil {
					chunk = out[written : written+rem]
				} else {
					chunk = make([]O, rem)
				}

				fetchFn := func(ctx context.Context, dst []I, max int) (int, error) {
					return 0, io.EOF // Already EOF
				}

				state := SplitState[I, S, P]{
					Pipe:        s.pipeState,
					InputSplit:  s.sp,
					OutputSplit: s,
					Fetch:       fetchFn,
					State:       s.splitConfig.State,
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
					return written, fmt.Errorf("transform split end split: %w", err)
				}
				if n > 0 {
					continue
				}
			}
			s.ended = true
		}

		// 3. Both EmitElements and EndSplit are exhausted
		if s.upstreamEOF && s.ended {
			return written, io.EOF
		}
	}

	return written, nil
}

func (s *transformSplit[I, O, S, P]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	if s.opts.CloseSplit != nil {
		s.opts.CloseSplit(context.Background(), SplitState[I, S, P]{
			Pipe:        s.pipeState,
			InputSplit:  s.sp,
			OutputSplit: s,
			Fetch:       s.sp.Read,
			State:       s.splitConfig.State,
		})
	}

	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("transform split close: %w", err)
	}
	return nil
}

func (s *transformSplit[I, O, S, P]) ElementTotal() optionalz.Optional[int] {
	if s.hasSplitConfig {
		if s.splitConfig.ElementTotal.IsPresent() {
			return s.splitConfig.ElementTotal
		}
		return optionalz.Empty[int]()
	}
	return s.sp.ElementTotal()
}

func (s *transformSplit[I, O, S, P]) IsOrdered() bool {
	if s.pipeState.Params.OutputPipe != nil {
		return s.pipeState.Params.OutputPipe.IsElementsOrdered()
	}
	return s.sp.IsOrdered()
}

func (s *transformSplit[I, O, S, P]) ByteSize() int {
	var zero O
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize()
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	return bufBytes + 64*sz
}
