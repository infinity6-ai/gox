package flowztkzipsplit

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// New creates a pull-based ZipSplit Pipe coordinating input pipes split-by-split using opts.
func New[I, O any](inputs []flowz.Pipe[I], opts Options[I, O]) flowz.Pipe[O] {
	if opts.Element == nil {
		panic("flowztkzipsplit: Element function must not be nil")
	}

	copiedInputs := make([]flowz.Pipe[I], len(inputs))
	copy(copiedInputs, inputs)

	return &zipSplitPipe[I, O]{
		inputs:        copiedInputs,
		opts:          opts,
		pendingSplits: make([][]flowz.Split[I], len(inputs)),
		branchEOF:     make([]bool, len(inputs)),
	}
}

type zipSplitPipe[I, O any] struct {
	mu            sync.Mutex
	inputs        []flowz.Pipe[I]
	pipeInfos     []flowz.PipeInfo
	opts          Options[I, O]
	pendingSplits [][]flowz.Split[I]
	branchEOF     []bool

	initOnce      sync.Once
	initErr       error
	pipeConfig    PipeConfig

	emittedSplits int
	activeSplits  int
	hitEOF        bool
	pipeClosed    bool
	endPipeCalled bool
	metrics       metric.AtomicMetrics
}

func (p *zipSplitPipe[I, O]) ensureInit(ctx context.Context) {
	p.initOnce.Do(func() {
		if ctx == nil {
			ctx = context.Background()
		}

		names := make([]string, len(p.inputs))
		p.pipeInfos = make([]flowz.PipeInfo, len(p.inputs))
		allSplitOrdered := true
		allElementOrdered := true

		var maxTotal int
		allTotalsKnown := true
		if len(p.inputs) == 0 {
			allTotalsKnown = true
			maxTotal = 0
		} else {
			for i, in := range p.inputs {
				names[i] = in.GetName()
				p.pipeInfos[i] = in
				if !in.IsSplitsOrdered() {
					allSplitOrdered = false
				}
				if !in.IsElementsOrdered() {
					allElementOrdered = false
				}
				if tot, ok := in.GetSplitTotal().Get(); ok {
					if tot > maxTotal {
						maxTotal = tot
					}
				} else {
					allTotalsKnown = false
				}
			}
		}

		p.pipeConfig = PipeConfig{
			Name:           fmt.Sprintf("zipsplit(%s)", strings.Join(names, ", ")),
			SplitOrdered:   allSplitOrdered,
			ElementOrdered: allElementOrdered,
		}
		if allTotalsKnown {
			p.pipeConfig.SplitTotal = optionalz.Present(maxTotal)
		} else {
			p.pipeConfig.SplitTotal = optionalz.Empty[int]()
		}

		if p.opts.BeginPipe != nil {
			p.initErr = p.opts.BeginPipe(ctx, p.pipeInfos, &p.pipeConfig)
		}
	})
}

func (p *zipSplitPipe[I, O]) GetName() string {
	p.ensureInit(context.Background())
	return p.pipeConfig.Name
}

func (p *zipSplitPipe[I, O]) GetSplitTotal() optionalz.Optional[int] {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pipeConfig.SplitTotal.IsPresent() {
		rem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		if rem < 0 {
			rem = 0
		}
		return optionalz.Present(rem)
	}
	return optionalz.Empty[int]()
}

func (p *zipSplitPipe[I, O]) IsSplitsOrdered() bool {
	p.ensureInit(context.Background())
	return p.pipeConfig.SplitOrdered
}

func (p *zipSplitPipe[I, O]) IsSplitsStatic() bool {
	p.ensureInit(context.Background())
	for _, in := range p.inputs {
		if !in.IsSplitsStatic() {
			return false
		}
	}
	return true
}

func (p *zipSplitPipe[I, O]) IsElementsOrdered() bool {
	p.ensureInit(context.Background())
	return p.pipeConfig.ElementOrdered
}

func (p *zipSplitPipe[I, O]) GetMetrics() metric.TelemetrySnapshot {
	snap := p.metrics.Snapshot()
	if len(p.inputs) > 0 {
		pipes := make([]metric.PipeSnapshot, 0, len(p.inputs))
		for _, in := range p.inputs {
			if in != nil {
				pipes = append(pipes, flowz.InPipeSnapshot(in))
			}
		}
		snap.Pipes = pipes
	}
	return snap
}

func (p *zipSplitPipe[I, O]) IsReadyNewSplits() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pipeClosed || p.hitEOF {
		return 0
	}
	if p.pipeConfig.SplitTotal.IsPresent() && p.emittedSplits >= p.pipeConfig.SplitTotal.Must() {
		return 0
	}

	allEOF := true
	for _, eof := range p.branchEOF {
		if !eof {
			allEOF = false
			break
		}
	}

	if allEOF {
		if p.pipeConfig.SplitTotal.IsPresent() && p.emittedSplits < p.pipeConfig.SplitTotal.Must() {
			return p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		}
		return 0
	}

	minReady := -1
	for k, in := range p.inputs {
		if p.branchEOF[k] {
			continue
		}
		r := in.IsReadyNewSplits()
		if minReady == -1 || r < minReady {
			minReady = r
		}
	}
	if minReady < 0 {
		return 0
	}
	if p.pipeConfig.SplitTotal.IsPresent() && p.emittedSplits+minReady > p.pipeConfig.SplitTotal.Must() {
		return p.pipeConfig.SplitTotal.Must() - p.emittedSplits
	}
	return minReady
}

func (p *zipSplitPipe[I, O]) IsReadyToRead() int {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.pipeClosed || p.hitEOF {
		return 0
	}

	minReady := -1
	for k, in := range p.inputs {
		if p.branchEOF[k] {
			continue
		}
		r := in.IsReadyToRead()
		if minReady == -1 || r < minReady {
			minReady = r
		}
	}
	if minReady < 0 {
		return 0
	}
	return minReady
}

func (p *zipSplitPipe[I, O]) IsFull() bool {
	p.ensureInit(context.Background())
	p.mu.Lock()
	defer p.mu.Unlock()

	for k, in := range p.inputs {
		if !p.branchEOF[k] && in.IsFull() {
			return true
		}
	}
	return false
}

func (p *zipSplitPipe[I, O]) ReadSplits(ctx context.Context, dst []flowz.Split[O]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("zipsplit read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.ensureInit(ctx)
	if p.initErr != nil {
		return 0, fmt.Errorf("zipsplit pipe begin: %w", p.initErr)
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
	if p.pipeConfig.SplitTotal.IsPresent() {
		maxRem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
		if want > maxRem {
			want = maxRem
		}
	}

	if want <= 0 {
		return p.checkEOF(ctx)
	}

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
				return 0, fmt.Errorf("zipsplit read branch %d: %w", k, err)
			}
			if n == 0 {
				break
			}
		}
	}

	available := want
	allEOF := true
	for k := 0; k < len(p.inputs); k++ {
		if !p.branchEOF[k] {
			allEOF = false
			if len(p.pendingSplits[k]) < available {
				available = len(p.pendingSplits[k])
			}
		}
	}

	if allEOF {
		if p.pipeConfig.SplitTotal.IsPresent() {
			maxRem := p.pipeConfig.SplitTotal.Must() - p.emittedSplits
			if want > maxRem {
				available = maxRem
			} else {
				available = want
			}
		} else {
			available = 0
		}
	}

	if available == 0 {
		if allEOF {
			return p.checkEOF(ctx)
		}
		return 0, nil
	}

	for i := 0; i < available; i++ {
		splitInputs := make([]flowz.Split[I], len(p.inputs))
		splitInfos := make([]flowz.SplitInfo, len(p.inputs))
		for k := 0; k < len(p.inputs); k++ {
			if len(p.pendingSplits[k]) > 0 {
				sp := p.pendingSplits[k][0]
				p.pendingSplits[k] = p.pendingSplits[k][1:]
				splitInputs[k] = sp
				splitInfos[k] = sp
			}
		}

		var maxElem int
		allElemKnown := true
		hasNonNil := false
		for _, sp := range splitInfos {
			if sp != nil {
				hasNonNil = true
				if tot, ok := sp.ElementTotal().Get(); ok {
					if tot > maxElem {
						maxElem = tot
					}
				} else {
					allElemKnown = false
				}
			}
		}

		splitConfig := SplitConfig{
			ElementOrdered: p.pipeConfig.ElementOrdered,
		}
		if hasNonNil && allElemKnown {
			splitConfig.ElementTotal = optionalz.Present(maxElem)
		} else if !hasNonNil {
			splitConfig.ElementTotal = optionalz.Present(0)
		} else {
			splitConfig.ElementTotal = optionalz.Empty[int]()
		}

		if p.opts.BeginSplit != nil {
			if err := p.opts.BeginSplit(ctx, splitInfos, &splitConfig); err != nil {
				return i, fmt.Errorf("zipsplit begin split: %w", err)
			}
		}

		dst[i] = newZipSplit(splitInputs, splitInfos, splitConfig, p.opts, p)
		p.emittedSplits++
		p.activeSplits++
	}

	p.checkEOF(ctx)
	return available, nil
}

func (p *zipSplitPipe[I, O]) checkEOF(ctx context.Context) (int, error) {
	if p.pipeConfig.SplitTotal.IsPresent() && p.emittedSplits >= p.pipeConfig.SplitTotal.Must() {
		p.hitEOF = true
	} else {
		allEOFAndEmpty := true
		for k := 0; k < len(p.inputs); k++ {
			if !p.branchEOF[k] || len(p.pendingSplits[k]) > 0 {
				allEOFAndEmpty = false
				break
			}
		}
		if allEOFAndEmpty {
			p.hitEOF = true
		}
	}

	if p.hitEOF {
		if p.activeSplits <= 0 {
			p.closePipeLocked()
		}
		if p.opts.EndPipe != nil && !p.endPipeCalled {
			p.endPipeCalled = true
			if err := p.opts.EndPipe(ctx, p.pipeInfos); err != nil {
				return 0, fmt.Errorf("zipsplit end pipe: %w", err)
			}
		}
		return 0, io.EOF
	}
	return 0, nil
}

func (p *zipSplitPipe[I, O]) onSplitClosed() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.activeSplits--
	if p.hitEOF && p.activeSplits <= 0 {
		p.closePipeLocked()
	}
}

func (p *zipSplitPipe[I, O]) closePipeLocked() {
	if !p.pipeClosed {
		p.pipeClosed = true
		if p.opts.ClosePipe != nil {
			p.opts.ClosePipe(context.Background(), p.pipeInfos)
		}
	}
}

type zipSplit[I, O any] struct {
	flowz.MemoryFetcher[O]
	mu            sync.Mutex
	inputSplits   []flowz.Split[I]
	splitInfos    []flowz.SplitInfo
	splitConfig   SplitConfig
	opts          Options[I, O]
	pipe          *zipSplitPipe[I, O]

	branchElemBuf [][]I
	branchElemCur []int
	branchElemEOF []bool

	emittedElems  int
	trailingBuf   []O
	trailingCur   int
	ended         bool
	closed        bool
}

func newZipSplit[I, O any](
	inputSplits []flowz.Split[I],
	splitInfos []flowz.SplitInfo,
	splitConfig SplitConfig,
	opts Options[I, O],
	pipe *zipSplitPipe[I, O],
) flowz.Split[O] {
	s := &zipSplit[I, O]{
		inputSplits:   inputSplits,
		splitInfos:    splitInfos,
		splitConfig:   splitConfig,
		opts:          opts,
		pipe:          pipe,
		branchElemBuf: make([][]I, len(inputSplits)),
		branchElemCur: make([]int, len(inputSplits)),
		branchElemEOF: make([]bool, len(inputSplits)),
	}
	for k, sp := range inputSplits {
		if sp == nil {
			s.branchElemEOF[k] = true
		}
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

func (s *zipSplit[I, O]) fetch(ctx context.Context, out []O, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("zipsplit split context: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: zipsplit split fetch max exceeds out slice length")
	}

	written := 0

	// Drain any trailing buffer from EndSplit
	if s.ended && s.trailingCur < len(s.trailingBuf) {
		rem := len(s.trailingBuf) - s.trailingCur
		chunk := max
		if rem < chunk {
			chunk = rem
		}
		if out != nil {
			copy(out[:chunk], s.trailingBuf[s.trailingCur:s.trailingCur+chunk])
		}
		s.trailingCur += chunk
		written += chunk
		if s.trailingCur >= len(s.trailingBuf) {
			return written, io.EOF
		}
		return written, nil
	}
	if s.ended {
		return 0, io.EOF
	}

	batchSize := s.opts.BatchSize
	if batchSize <= 0 {
		batchSize = 64
	}

	for written < max {
		if s.splitConfig.ElementTotal.IsPresent() && s.emittedElems >= s.splitConfig.ElementTotal.Must() {
			if err := s.callEndSplit(ctx); err != nil {
				return written, err
			}
			return written, io.EOF
		}

		// Fill buffers
		for k := 0; k < len(s.inputSplits); k++ {
			if !s.branchElemEOF[k] && s.branchElemCur[k] >= len(s.branchElemBuf[k]) {
				buf := make([]I, batchSize)
				n, err := s.inputSplits[k].Read(ctx, buf, batchSize)
				if n > 0 {
					s.branchElemBuf[k] = buf[:n]
					s.branchElemCur[k] = 0
				} else {
					s.branchElemBuf[k] = nil
					s.branchElemCur[k] = 0
				}
				if err == io.EOF {
					s.branchElemEOF[k] = true
				} else if err != nil {
					return written, fmt.Errorf("zipsplit read input %d: %w", k, err)
				}
			}
		}

		allEOF := true
		for k := 0; k < len(s.inputSplits); k++ {
			if !s.branchElemEOF[k] && s.branchElemCur[k] < len(s.branchElemBuf[k]) {
				allEOF = false
				break
			}
		}

		if allEOF {
			if s.splitConfig.ElementTotal.IsPresent() && s.emittedElems < s.splitConfig.ElementTotal.Must() {
				elements := make([]*I, len(s.inputSplits))
				elem, err := s.opts.Element(ctx, elements)
				if err != nil {
					return written, fmt.Errorf("zipsplit element: %w", err)
				}
				if out != nil {
					out[written] = elem
				}
				written++
				s.emittedElems++
				s.pipe.metrics.ElementsOut.Add(1)
				continue
			}

			if err := s.callEndSplit(ctx); err != nil {
				return written, err
			}
			break
		}

		elements := make([]*I, len(s.inputSplits))
		for k := 0; k < len(s.inputSplits); k++ {
			if !s.branchElemEOF[k] && s.branchElemCur[k] < len(s.branchElemBuf[k]) {
				elements[k] = &s.branchElemBuf[k][s.branchElemCur[k]]
				s.branchElemCur[k]++
			}
		}

		elem, err := s.opts.Element(ctx, elements)
		if err != nil {
			return written, fmt.Errorf("zipsplit element: %w", err)
		}
		if out != nil {
			out[written] = elem
		}
		written++
		s.emittedElems++
		s.pipe.metrics.ElementsOut.Add(1)
	}

	if s.ended && s.trailingCur < len(s.trailingBuf) && written < max {
		rem := len(s.trailingBuf) - s.trailingCur
		chunk := max - written
		if rem < chunk {
			chunk = rem
		}
		if out != nil {
			copy(out[written:written+chunk], s.trailingBuf[s.trailingCur:s.trailingCur+chunk])
		}
		s.trailingCur += chunk
		written += chunk
	}

	if s.ended && s.trailingCur >= len(s.trailingBuf) {
		return written, io.EOF
	}

	return written, nil
}

func (s *zipSplit[I, O]) callEndSplit(ctx context.Context) error {
	if s.ended {
		return nil
	}
	s.ended = true
	if s.opts.EndSplit != nil {
		trailing, err := s.opts.EndSplit(ctx, s.splitInfos)
		if err != nil {
			return fmt.Errorf("zipsplit end split: %w", err)
		}
		s.trailingBuf = trailing
		s.trailingCur = 0
	}
	return nil
}

func (s *zipSplit[I, O]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil
	}
	s.closed = true

	if s.opts.CloseSplit != nil {
		s.opts.CloseSplit(context.Background(), s.splitInfos)
	}

	var firstErr error
	for _, sp := range s.inputSplits {
		if sp != nil {
			if err := sp.Close(); err != nil && firstErr == nil {
				firstErr = fmt.Errorf("zipsplit close input: %w", err)
			}
		}
	}

	s.pipe.onSplitClosed()
	return firstErr
}

func (s *zipSplit[I, O]) ElementTotal() optionalz.Optional[int] {
	if s.splitConfig.ElementTotal.IsPresent() {
		rem := s.splitConfig.ElementTotal.Must() - s.emittedElems
		if rem < 0 {
			rem = 0
		}
		return optionalz.Present(rem)
	}
	return optionalz.Empty[int]()
}

func (s *zipSplit[I, O]) IsOrdered() bool {
	return s.splitConfig.ElementOrdered
}

func (s *zipSplit[I, O]) ByteSize() int {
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
