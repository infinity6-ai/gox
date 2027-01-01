package flowztktransformn

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// New creates a pull-based multi-input transform Pipe wrapping inputs with opts.
func New[I, O, S, P any](inputs []flowz.Pipe[I], opts Options[I, O, S, P]) flowz.Pipe[O] {
	copiedInputs := make([]flowz.Pipe[I], len(inputs))
	copy(copiedInputs, inputs)

	return &transformNPipe[I, O, S, P]{
		inputs:        copiedInputs,
		opts:          opts,
		pendingSplits: make([][]flowz.Split[I], len(inputs)),
		branchEOF:     make([]bool, len(inputs)),
	}
}

// Transform is an alias for New.
func Transform[I, O, S, P any](inputs []flowz.Pipe[I], opts Options[I, O, S, P]) flowz.Pipe[O] {
	return New(inputs, opts)
}

// Zip2 creates a Pipe that pairs elements from in1 and in2 in lockstep using zipFn.
func Zip2[T, O any](in1, in2 flowz.Pipe[T], zipFn func(a, b T) O) flowz.Pipe[O] {
	return New([]flowz.Pipe[T]{in1, in2}, Options[T, O, any, any]{
		Readiness: ReadinessAll,
		EmitElements: func(ctx context.Context, state SplitState[T, any, any], out []O) (int, error) {
			buf1 := make([]T, len(out))
			buf2 := make([]T, len(out))
			n1, err1 := state.Fetches[0](ctx, buf1, len(out))
			n2, err2 := state.Fetches[1](ctx, buf2, len(out))
			count := min(n1, n2)
			for i := 0; i < count; i++ {
				out[i] = zipFn(buf1[i], buf2[i])
			}
			if err1 == io.EOF || err2 == io.EOF {
				return count, io.EOF
			}
			if count == 0 {
				if err1 != nil {
					return 0, fmt.Errorf("zip2 branch 0 read: %w", err1)
				}
				if err2 != nil {
					return 0, fmt.Errorf("zip2 branch 1 read: %w", err2)
				}
			}
			return count, nil
		},
	})
}

type transformNPipe[I, O, S, P any] struct {
	mu            sync.Mutex
	inputs        []flowz.Pipe[I]
	opts          Options[I, O, S, P]
	pendingSplits [][]flowz.Split[I]
	branchEOF     []bool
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

func (p *transformNPipe[I, O, S, P]) ensureInit(ctx context.Context) {
	p.initOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}
		if p.opts.BeginPipe != nil {
			inputInfos := make([]flowz.PipeInfo, len(p.inputs))
			for i, in := range p.inputs {
				inputInfos[i] = in
			}
			params := PipeParams{
				InputPipes: inputInfos,
				OutputPipe: p,
			}
			p.pipeConfig, p.initErr = p.opts.BeginPipe(ctx, params)
			if p.initErr == nil {
				p.hasPipeConfig = true
				p.pipeState = p.pipeConfig.State
			}
		}
	})
}

func (p *transformNPipe[I, O, S, P]) pipeStateLocked() PipeState[P] {
	inputInfos := make([]flowz.PipeInfo, len(p.inputs))
	for i, in := range p.inputs {
		inputInfos[i] = in
	}
	return PipeState[P]{
		Params: PipeParams{
			InputPipes: inputInfos,
			OutputPipe: p,
		},
		State: p.pipeState,
	}
}

func (p *transformNPipe[I, O, S, P]) ReadSplits(ctx context.Context, dst []flowz.Split[O]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("transformn read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}
	if len(p.inputs) == 0 {
		return 0, io.EOF
	}

	p.ensureInit(ctx)
	if p.initErr != nil {
		return 0, fmt.Errorf("transformn pipe begin: %w", p.initErr)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hitEOF {
		if p.activeSplits <= 0 {
			p.closePipeLocked()
		}
		return 0, io.EOF
	}

	want := len(dst)
	for k := 0; k < len(p.inputs); k++ {
		for len(p.pendingSplits[k]) < want && !p.branchEOF[k] {
			needed := want - len(p.pendingSplits[k])
			buf := make([]flowz.Split[I], needed)
			n, err := p.inputs[k].ReadSplits(ctx, buf)
			if n > 0 {
				p.pendingSplits[k] = append(p.pendingSplits[k], buf[:n]...)
			}
			if err == io.EOF {
				p.branchEOF[k] = true
				break
			}
			if err != nil {
				return 0, fmt.Errorf("transformn read branch %d: %w", k, err)
			}
			if n == 0 {
				break
			}
		}
	}

	var available int
	if p.opts.Readiness == ReadinessAny {
		for k := 0; k < len(p.inputs); k++ {
			if len(p.pendingSplits[k]) > available {
				available = len(p.pendingSplits[k])
			}
		}
		if available > want {
			available = want
		}

		if available == 0 {
			allEOF := true
			for k := 0; k < len(p.inputs); k++ {
				if !p.branchEOF[k] || len(p.pendingSplits[k]) > 0 {
					allEOF = false
					break
				}
			}
			if allEOF {
				p.hitEOF = true
				if p.activeSplits <= 0 {
					p.closePipeLocked()
				}
				return 0, io.EOF
			}
			return 0, nil
		}
	} else {
		available = want
		for k := 0; k < len(p.inputs); k++ {
			if len(p.pendingSplits[k]) < available {
				available = len(p.pendingSplits[k])
			}
		}

		if available == 0 {
			for k := 0; k < len(p.inputs); k++ {
				if p.branchEOF[k] && len(p.pendingSplits[k]) == 0 {
					p.hitEOF = true
					break
				}
			}
			if p.hitEOF {
				if p.activeSplits <= 0 {
					p.closePipeLocked()
				}
				return 0, io.EOF
			}
			return 0, nil
		}
	}

	splitInputs := make([][]flowz.Split[I], available)
	inInfos := make([][]flowz.SplitInfo, available)

	for i := 0; i < available; i++ {
		splitInputs[i] = make([]flowz.Split[I], len(p.inputs))
		inInfos[i] = make([]flowz.SplitInfo, len(p.inputs))
		for k := 0; k < len(p.inputs); k++ {
			if len(p.pendingSplits[k]) > 0 {
				sp := p.pendingSplits[k][0]
				p.pendingSplits[k] = p.pendingSplits[k][1:]
				splitInputs[i][k] = sp
				inInfos[i][k] = sp
			}
		}
	}

	pipeState := p.pipeStateLocked()
	splitConfigs := make([]SplitConfig[S], available)
	hasSplitConfig := false

	if p.opts.BeginSplits != nil {
		dfz := deferz.New(ctx)
		defer dfz.Close()
		for _, splits := range splitInputs {
			for _, sp := range splits {
				if sp != nil {
					dfz.AddCloserS(sp)
				}
			}
		}

		_, err := p.opts.BeginSplits(ctx, pipeState, inInfos, splitConfigs)
		if err != nil {
			return 0, fmt.Errorf("transformn begin splits: %w", err)
		}
		dfz.Clean()
		hasSplitConfig = true
	}

	for i := 0; i < available; i++ {
		dst[i] = newTransformNSplit(splitInputs[i], p.opts, pipeState, hasSplitConfig, splitConfigs[i], p)
		p.emittedSplits++
		p.activeSplits++
	}

	if p.opts.Readiness == ReadinessAny {
		allEOF := true
		for k := 0; k < len(p.inputs); k++ {
			if !p.branchEOF[k] || len(p.pendingSplits[k]) > 0 {
				allEOF = false
				break
			}
		}
		if allEOF {
			p.hitEOF = true
		}
	} else {
		for k := 0; k < len(p.inputs); k++ {
			if p.branchEOF[k] && len(p.pendingSplits[k]) == 0 {
				p.hitEOF = true
				break
			}
		}
	}

	return available, nil
}

func (p *transformNPipe[I, O, S, P]) onSplitClosed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.activeSplits--
	if p.hitEOF && p.activeSplits <= 0 {
		p.closePipeLocked()
	}
}

func (p *transformNPipe[I, O, S, P]) closePipeLocked() {
	if !p.pipeClosed {
		p.pipeClosed = true
		if p.opts.ClosePipe != nil {
			p.opts.ClosePipe(context.Background(), p.pipeStateLocked())
		}
	}
}

func (p *transformNPipe[I, O, S, P]) GetName() string {
	if p.opts.Name != "" {
		return p.opts.Name
	}
	names := make([]string, len(p.inputs))
	for i, in := range p.inputs {
		names[i] = in.GetName()
	}
	return fmt.Sprintf("transformn(%s)", strings.Join(names, ", "))
}

func (p *transformNPipe[I, O, S, P]) GetSplitTotal() optionalz.Optional[int] {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.hasPipeConfig && p.pipeConfig.SplitTotal.IsPresent() {
		rem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		if rem < 0 {
			rem = 0
		}
		return optionalz.Present(rem)
	}

	if len(p.inputs) == 0 {
		return optionalz.Present(0)
	}

	allKnown := true
	minTotal := 0
	for i, in := range p.inputs {
		tot := in.GetSplitTotal()
		if !tot.IsPresent() {
			allKnown = false
			break
		}
		if i == 0 || tot.Must() < minTotal {
			minTotal = tot.Must()
		}
	}
	if allKnown {
		return optionalz.Present(minTotal)
	}
	return optionalz.Empty[int]()
}

func (p *transformNPipe[I, O, S, P]) IsSplitsOrdered() bool {
	p.ensureInit(context.Background())
	if p.hasPipeConfig {
		return p.pipeConfig.SplitsOrdered
	}
	for _, in := range p.inputs {
		if !in.IsSplitsOrdered() {
			return false
		}
	}
	return true
}

func (p *transformNPipe[I, O, S, P]) IsSplitsStatic() bool {
	p.ensureInit(context.Background())
	if p.hasPipeConfig && p.pipeConfig.SplitsStatic.IsPresent() {
		return p.pipeConfig.SplitsStatic.Must()
	}
	for _, in := range p.inputs {
		if !in.IsSplitsStatic() {
			return false
		}
	}
	return true
}

func (p *transformNPipe[I, O, S, P]) IsElementsOrdered() bool {
	p.ensureInit(context.Background())
	if p.hasPipeConfig {
		return p.pipeConfig.ElementsOrdered
	}
	for _, in := range p.inputs {
		if !in.IsElementsOrdered() {
			return false
		}
	}
	return true
}

func (p *transformNPipe[I, O, S, P]) GetMetrics() metric.TelemetrySnapshot {
	snap := p.metrics.Snapshot()
	if snap.TotalElements == nil && len(p.inputs) > 0 && p.inputs[0] != nil {
		snap.TotalElements = p.inputs[0].GetMetrics().TotalElements
	}
	if snap.TotalWork == nil && len(p.inputs) > 0 && p.inputs[0] != nil {
		snap.TotalWork = p.inputs[0].GetMetrics().TotalWork
	}
	if len(p.inputs) > 0 {
		pipes := make([]metric.PipeSnapshot, 0, len(p.inputs))
		for _, in := range p.inputs {
			if in != nil {
				pipes = append(pipes, flowz.InPipeSnapshot(in))
			}
		}
		snap.Pipes = pipes
	}
	if p.opts.Metrics != nil {
		snap = p.opts.Metrics(snap)
	}
	return snap
}

func (p *transformNPipe[I, O, S, P]) IsReadyNewSplits() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pipeClosed || p.hitEOF {
		return 0
	}

	branchReadiness := make([]int, len(p.inputs))
	for i, in := range p.inputs {
		branchReadiness[i] = in.IsReadyNewSplits()
	}

	if p.opts.CustomReadyNewSplits != nil {
		return p.opts.CustomReadyNewSplits(p.pipeStateLocked(), branchReadiness)
	}

	if p.opts.Readiness == ReadinessAny {
		total := 0
		for _, r := range branchReadiness {
			total += r
		}
		return total
	}

	if len(branchReadiness) == 0 {
		return 0
	}
	minR := branchReadiness[0]
	for _, r := range branchReadiness[1:] {
		if r < minR {
			minR = r
		}
	}
	return minR
}

func (p *transformNPipe[I, O, S, P]) IsReadyToRead() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pipeClosed || p.hitEOF {
		return 0
	}

	if len(p.inputs) == 0 {
		return 0
	}

	if p.opts.Readiness == ReadinessAny {
		total := 0
		for _, in := range p.inputs {
			total += in.IsReadyToRead()
		}
		return total
	}

	minR := p.inputs[0].IsReadyToRead()
	for _, in := range p.inputs[1:] {
		r := in.IsReadyToRead()
		if r < minR {
			minR = r
		}
	}
	return minR
}

func (p *transformNPipe[I, O, S, P]) IsFull() bool {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, in := range p.inputs {
		if in.IsFull() {
			return true
		}
	}
	return false
}

type transformNSplit[I, O, S, P any] struct {
	flowz.MemoryFetcher[O]
	inputSplits    []flowz.Split[I]
	opts           Options[I, O, S, P]
	pipeState      PipeState[P]
	hasSplitConfig bool
	splitConfig    SplitConfig[S]
	pipe           *transformNPipe[I, O, S, P]
	mu             sync.Mutex
	upstreamEOF    bool
	ended          bool
	closed         bool
}

func newTransformNSplit[I, O, S, P any](
	inputSplits []flowz.Split[I],
	opts Options[I, O, S, P],
	pipeState PipeState[P],
	hasSplitConfig bool,
	splitConfig SplitConfig[S],
	pipe *transformNPipe[I, O, S, P],
) flowz.Split[O] {
	s := &transformNSplit[I, O, S, P]{
		inputSplits:    inputSplits,
		opts:           opts,
		pipeState:      pipeState,
		hasSplitConfig: hasSplitConfig,
		splitConfig:    splitConfig,
		pipe:           pipe,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

func (s *transformNSplit[I, O, S, P]) fetch(ctx context.Context, out []O, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("transformn split context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: transformn split fetch max exceeds out slice length")
	}

	written := 0

	fetches := make([]flowz.Fetch[I], len(s.inputSplits))
	inputInfos := make([]flowz.SplitInfo, len(s.inputSplits))
	for i, sp := range s.inputSplits {
		if sp != nil {
			fetches[i] = sp.Read
			inputInfos[i] = sp
		} else {
			fetches[i] = func(ctx context.Context, out []I, max int) (int, error) {
				return 0, io.EOF
			}
		}
	}

	for written < max {
		if !s.upstreamEOF && s.opts.EmitElements != nil {
			rem := max - written
			var chunk []O
			if out != nil {
				chunk = out[written : written+rem]
			} else {
				chunk = make([]O, rem)
			}

			state := SplitState[I, S, P]{
				Pipe:        s.pipeState,
				InputSplits: inputInfos,
				OutputSplit: s,
				Fetches:     fetches,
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
				return written, fmt.Errorf("transformn split emit elements: %w", err)
			}
			if n > 0 {
				continue
			}
			if n == 0 && err == nil {
				break
			}
		} else if s.opts.EmitElements == nil {
			s.upstreamEOF = true
		}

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
					Pipe:        s.pipeState,
					InputSplits: inputInfos,
					OutputSplit: s,
					Fetches:     fetches,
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
					return written, fmt.Errorf("transformn split end split: %w", err)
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

		if s.upstreamEOF && s.ended {
			return written, io.EOF
		}
	}

	return written, nil
}

func (s *transformNSplit[I, O, S, P]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	inputInfos := make([]flowz.SplitInfo, len(s.inputSplits))
	for i, sp := range s.inputSplits {
		if sp != nil {
			inputInfos[i] = sp
		}
	}

	if s.opts.CloseSplit != nil {
		s.opts.CloseSplit(context.Background(), SplitState[I, S, P]{
			Pipe:        s.pipeState,
			InputSplits: inputInfos,
			OutputSplit: s,
			State:       s.splitConfig.State,
		})
	}

	var firstErr error
	for _, sp := range s.inputSplits {
		if sp != nil {
			if err := sp.Close(); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("transformn split close input: %w", err)
			}
		}
	}

	if s.pipe != nil {
		s.pipe.onSplitClosed()
	}

	return firstErr
}

func (s *transformNSplit[I, O, S, P]) ElementTotal() optionalz.Optional[int] {
	if s.hasSplitConfig && s.splitConfig.ElementTotal.IsPresent() {
		return s.splitConfig.ElementTotal
	}
	return optionalz.Empty[int]()
}

func (s *transformNSplit[I, O, S, P]) IsOrdered() bool {
	if s.pipeState.Params.OutputPipe != nil {
		return s.pipeState.Params.OutputPipe.IsElementsOrdered()
	}
	return true
}

func (s *transformNSplit[I, O, S, P]) ByteSize() int {
	var zero O
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize()
	for _, sp := range s.inputSplits {
		if sizer, ok := sp.(element.Sizer); ok {
			bufBytes += sizer.ByteSize()
		}
	}
	return bufBytes + 64*sz
}
