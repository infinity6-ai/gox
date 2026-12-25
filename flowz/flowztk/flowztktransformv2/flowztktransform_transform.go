package flowztktransformv2

import (
	"context"
	"fmt"
	"io"
	"sync"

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
	mu         sync.Mutex
	in         flowz.Pipe[I]
	opts       Options[I, O, S, P]
	initOnce   sync.Once
	initErr    error
	pipeState  P
	pipeClosed bool
	metrics    metric.AtomicMetrics
}

func (p *transformPipe[I, O, S, P]) ReadSplits(ctx context.Context, dst []flowz.Split[O]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	p.initOnce.Do(func() {
		if p.opts.BeginPipe != nil {
			params := PipeParams{Pipe: p.in}
			p.pipeState, p.initErr = p.opts.BeginPipe(ctx, params)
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

	splitStates := make([]S, n)
	pipeState := PipeState[P]{
		Params: PipeParams{Pipe: p.in},
		State:  p.pipeState,
	}

	if p.opts.BeginSplits != nil {
		infos := make([]flowz.SplitInfo, n)
		for i := 0; i < n; i++ {
			infos[i] = inSplits[i]
		}
		_, err := p.opts.BeginSplits(ctx, pipeState, infos, splitStates)
		if err != nil {
			for i := 0; i < n; i++ {
				_ = inSplits[i].Close()
			}
			return 0, fmt.Errorf("transform pipe begin splits: %w", err)
		}
	}

	for i := 0; i < n; i++ {
		dst[i] = newTransformSplit(inSplits[i], p.opts, pipeState, splitStates[i])
		p.metrics.ElementsOut.Add(1)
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
		if p.opts.DeferPipe != nil {
			p.opts.DeferPipe(context.Background(), PipeState[P]{
				Params: PipeParams{Pipe: p.in},
				State:  p.pipeState,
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

func (p *transformPipe[I, O, S, P]) GetSplitTotal() (int, bool) {
	return p.in.GetSplitTotal()
}

func (p *transformPipe[I, O, S, P]) IsSplitsOrdered() bool {
	return p.in.IsSplitsOrdered()
}

func (p *transformPipe[I, O, S, P]) IsElementsOrdered() bool {
	return p.in.IsElementsOrdered()
}

func (p *transformPipe[I, O, S, P]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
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
	sp          flowz.Split[I]
	opts        Options[I, O, S, P]
	pipeState   PipeState[P]
	splitState  S
	mu          sync.Mutex
	upstreamEOF bool
	ended       bool
	closed      bool
}

func newTransformSplit[I, O, S, P any](
	sp flowz.Split[I],
	opts Options[I, O, S, P],
	pipeState PipeState[P],
	splitState S,
) flowz.Split[O] {
	s := &transformSplit[I, O, S, P]{
		sp:         sp,
		opts:       opts,
		pipeState:  pipeState,
		splitState: splitState,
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

			state := SplitState[I, S, P]{
				Pipe:  s.pipeState,
				Split: s.sp,
				Fetch: s.sp.Read,
				State: s.splitState,
			}

			n, err := s.opts.EmitElements(ctx, state, chunk)
			if n > 0 {
				written += n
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

				state := SplitState[I, S, P]{
					Pipe:  s.pipeState,
					Split: s.sp,
					Fetch: s.sp.Read,
					State: s.splitState,
				}

				n, err := s.opts.EndSplit(ctx, state, chunk)
				if n > 0 {
					written += n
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

	if s.opts.DeferSplit != nil {
		s.opts.DeferSplit(context.Background(), SplitState[I, S, P]{
			Pipe:  s.pipeState,
			Split: s.sp,
			Fetch: s.sp.Read,
			State: s.splitState,
		})
	}

	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("transform split close: %w", err)
	}
	return nil
}

func (s *transformSplit[I, O, S, P]) Len() (int, bool) {
	return s.sp.Len()
}

func (s *transformSplit[I, O, S, P]) IsOrdered() bool {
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
