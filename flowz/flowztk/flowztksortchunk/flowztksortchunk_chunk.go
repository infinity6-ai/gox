package flowztksortchunk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

var (
	_ flowz.Pipe[any] = (*sortchunkPipe[any])(nil)
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztksortchunk: input pipe must not be nil")

	// ErrNilLessFunc is returned when Options.Less is nil.
	ErrNilLessFunc = errors.New("flowztksortchunk: Less function is required")

	// ErrInvalidOptions is returned when configuration values are invalid.
	ErrInvalidOptions = errors.New("flowztksortchunk: invalid options")
)

// Options configures the flowztksortchunk stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// Less reports whether element a should be ordered before element b.
	// Required.
	Less func(a, b T) bool

	// MaxMemory specifies the maximum byte budget for each sorted chunk in RAM.
	// If <= 0, defaults to 10MB (10 * 1024 * 1024).
	MaxMemory int64

	// BatchSize specifies chunk size pulled from upstream when refilling.
	// Defaults to 256 if <= 0.
	BatchSize int

	// Concurrency hints how many splits downstream workers can process in parallel.
	// Defaults to 4 if <= 0.
	Concurrency int
}

// New creates a pull-based transform Pipe that divides input splits into
// sorted in-memory chunk splits bounded by MaxMemory.
func New[T any](in flowz.Pipe[T], opts Options[T]) (flowz.Pipe[T], error) {
	if in == nil {
		return nil, ErrNilPipe
	}
	if opts.Less == nil {
		return nil, ErrNilLessFunc
	}
	if opts.MaxMemory < 0 {
		return nil, fmt.Errorf("%w: MaxMemory cannot be negative", ErrInvalidOptions)
	}

	maxMem := opts.MaxMemory
	if maxMem <= 0 {
		maxMem = 10 * 1024 * 1024 // 10MB default
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = 4
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("sortchunk(%s)", in.GetName())
	}

	return &sortchunkPipe[T]{
		in:          in,
		opts:        opts,
		maxMem:      maxMem,
		batchSize:   batchSize,
		concurrency: concurrency,
		name:        name,
	}, nil
}

type sortchunkPipe[T any] struct {
	in          flowz.Pipe[T]
	opts        Options[T]
	maxMem      int64
	batchSize   int
	concurrency int
	name        string

	mu             sync.Mutex
	currentInSplit flowz.Split[T]
	itemBuf        []T
	itemCursor     int
	upstreamEOF    bool
	exhausted      bool
	metrics        metric.AtomicMetrics
}

func (p *sortchunkPipe[T]) GetName() string {
	return p.name
}

func (p *sortchunkPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (p *sortchunkPipe[T]) IsSplitsOrdered() bool {
	return false
}

func (p *sortchunkPipe[T]) IsSplitsStatic() bool {
	return false
}

func (p *sortchunkPipe[T]) IsElementsOrdered() bool {
	return true
}

func (p *sortchunkPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *sortchunkPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.exhausted {
		return 0
	}

	upstreamReady := p.in.IsReadyNewSplits()
	if upstreamReady > 1 {
		return upstreamReady
	}

	if p.currentInSplit != nil || p.itemCursor < len(p.itemBuf) || upstreamReady > 0 {
		return p.concurrency
	}

	return 0
}

func (p *sortchunkPipe[T]) IsReadyToRead() int {
	return p.in.IsReadyToRead()
}

func (p *sortchunkPipe[T]) IsFull() bool {
	return p.in.IsFull()
}

// Close closes any active in-flight upstream split.
func (p *sortchunkPipe[T]) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.currentInSplit != nil {
		err := p.currentInSplit.Close()
		p.currentInSplit = nil
		return err
	}
	return nil
}

// ReadSplits pulls elements up to maxMem bytes from the upstream stream,
// sorts them in memory with opts.Less, and returns a sorted Split.
func (p *sortchunkPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		_ = p.Close()
		return 0, fmt.Errorf("sortchunk read splits context: %w", err)
	}

	chunk, err := p.extractNextChunk(ctx)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return 0, io.EOF
		}
		return 0, fmt.Errorf("sortchunk extract next chunk: %w", err)
	}

	// Sort chunk slice outside the lock for parallel sorting across workers
	sort.SliceStable(chunk, func(i, j int) bool {
		return p.opts.Less(chunk[i], chunk[j])
	})

	dst[0] = flowz.NewSliceSplit(chunk, true)
	p.metrics.ElementsOut.Add(int64(len(chunk)))
	return 1, nil
}

// extractNextChunk extracts items up to maxMem bytes from the current split under the mutex.
func (p *sortchunkPipe[T]) extractNextChunk(ctx context.Context) ([]T, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.exhausted {
		return nil, io.EOF
	}

	var chunk []T
	var chunkBytes int64

	for {
		if err := ctx.Err(); err != nil {
			if p.currentInSplit != nil {
				_ = p.currentInSplit.Close()
				p.currentInSplit = nil
			}
			return nil, fmt.Errorf("extract chunk: %w", err)
		}

		// 1. Drain items from existing itemBuf if available
		if p.itemCursor < len(p.itemBuf) {
			item := p.itemBuf[p.itemCursor]
			sz := element.SizeOf(item)
			if sz <= 0 {
				sz = 8
			}

			// If adding this item exceeds maxMem and chunk is non-empty,
			// yield the chunk and leave this item for the next chunk.
			if len(chunk) > 0 && chunkBytes+int64(sz) > p.maxMem {
				return chunk, nil
			}

			chunk = append(chunk, item)
			chunkBytes += int64(sz)
			p.itemCursor++
			p.metrics.ElementsIn.Add(1)
			continue
		}

		// 2. If itemBuf is exhausted but the current split has already finished,
		// we must not bleed into the next split; emit the chunk for this split.
		if p.currentInSplit == nil && len(chunk) > 0 {
			return chunk, nil
		}

		// 3. itemBuf is exhausted. If currentInSplit is active, read more items from it.
		if p.currentInSplit != nil {
			readSlice := make([]T, p.batchSize)
			n, sErr := p.currentInSplit.Read(ctx, readSlice, p.batchSize)
			if n > 0 {
				p.itemBuf = readSlice[:n]
				p.itemCursor = 0
			}
			if sErr == io.EOF {
				_ = p.currentInSplit.Close()
				p.currentInSplit = nil
			} else if sErr != nil {
				_ = p.currentInSplit.Close()
				p.currentInSplit = nil
				return nil, fmt.Errorf("read current split: %w", sErr)
			}
			if n > 0 {
				continue
			}
			// If n == 0 and EOF reached, loop will hit condition 2 above and emit chunk if len(chunk) > 0
			if len(chunk) > 0 {
				return chunk, nil
			}
			continue
		}

		// 4. currentInSplit is nil and itemBuf is empty. Fetch next split from upstream.
		if p.upstreamEOF {
			p.exhausted = true
			if len(chunk) > 0 {
				return chunk, nil
			}
			return nil, io.EOF
		}

		var inBuf [1]flowz.Split[T]
		n, rErr := p.in.ReadSplits(ctx, inBuf[:])
		if rErr == io.EOF {
			p.upstreamEOF = true
		}
		if rErr != nil && rErr != io.EOF {
			return nil, fmt.Errorf("read upstream split: %w", rErr)
		}
		if n == 0 {
			if p.upstreamEOF {
				p.exhausted = true
				if len(chunk) > 0 {
					return chunk, nil
				}
				return nil, io.EOF
			}
			// Upstream has no split ready right now
			if len(chunk) > 0 {
				return chunk, nil
			}
			return nil, nil
		}

		p.currentInSplit = inBuf[0]
	}
}
