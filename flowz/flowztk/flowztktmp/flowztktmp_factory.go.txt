package flowztktmp

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

var (
	_ flowz.Pipe[any]  = (*stagedPipe[any])(nil)
	_ flowz.Split[any] = (*diskSplit[any])(nil)
)

// Factory provides replayable access to staged splits and elements.
type Factory[T any] interface {
	io.Closer

	// NewPipe returns a fresh Pipe[T] reproducing all original splits and elements in order.
	NewPipe() (flowz.Pipe[T], error)

	// SplitTotal returns the total count of staged splits.
	SplitTotal() int

	// ElementTotal returns the total count of staged elements across all splits.
	ElementTotal() int

	// ByteSize returns the total byte size staged across all splits.
	ByteSize() int64

	// IsOnDisk reports whether staged data was spilled to disk.
	IsOnDisk() bool
}

// tmpFactory provides replayable Pipe instances from staged data.
type tmpFactory[T any] struct {
	mu            sync.Mutex
	task          *Task[T]
	codec         element.Codec[T]
	splits        []*stagedSplit[T]
	totalElements int
	onDisk        bool
	tmpDir        string
	splitsOrdered bool
	elemOrdered   bool
	ready         bool
	closed        bool
}

func (f *tmpFactory[T]) SplitTotal() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.splits)
}

func (f *tmpFactory[T]) ElementTotal() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.totalElements
}

func (f *tmpFactory[T]) ByteSize() int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var total int64
	for _, sp := range f.splits {
		if sp != nil {
			total += sp.byteSize
		}
	}
	return total
}

func (f *tmpFactory[T]) IsOnDisk() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.onDisk
}

func (f *tmpFactory[T]) NewPipe() (flowz.Pipe[T], error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return nil, ErrClosed
	}
	if !f.ready {
		return nil, ErrNotReady
	}

	p := &stagedPipe[T]{
		factory:         f,
		splitsOrdered:   f.splitsOrdered,
		elementsOrdered: f.elemOrdered,
	}
	p.metrics.ElementsIn.Store(int64(f.totalElements))
	p.metrics.SetTotalElements(int64(f.totalElements))
	return p, nil
}

func (f *tmpFactory[T]) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return nil
	}
	f.closed = true

	if f.tmpDir != "" {
		if err := os.RemoveAll(f.tmpDir); err != nil {
			return fmt.Errorf("remove tmp dir: %w", err)
		}
	}
	f.splits = nil
	return nil
}

// stagedPipe streams staged splits to downstream consumers.
type stagedPipe[T any] struct {
	mu              sync.Mutex
	factory         *tmpFactory[T]
	cursor          int
	splitsOrdered   bool
	elementsOrdered bool
	metrics         metric.AtomicMetrics
}

func (p *stagedPipe[T]) GetName() string {
	return "flowztktmp_pipe"
}

func (p *stagedPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("staged pipe read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cursor >= len(p.factory.splits) {
		return 0, io.EOF
	}

	n := 0
	for n < len(dst) && p.cursor < len(p.factory.splits) {
		sp := p.factory.splits[p.cursor]
		if sp == nil {
			p.cursor++
			continue
		}

		if sp.filePath != "" {
			ds, err := newDiskSplit(sp.filePath, sp.elemCount, sp.ordered, sp.compressed, p.factory.codec)
			if err != nil {
				return n, fmt.Errorf("open disk split: %w", err)
			}
			dst[n] = ds
		} else {
			dst[n] = flowz.NewSliceSplit(sp.items, sp.ordered)
		}

		p.cursor++
		n++
		p.metrics.ElementsOut.Add(int64(sp.elemCount))
	}

	return n, nil
}

func (p *stagedPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.factory.splits) - p.cursor
	if rem < 0 {
		rem = 0
	}
	return optionalz.Present(rem)
}

func (p *stagedPipe[T]) IsSplitsOrdered() bool {
	return p.splitsOrdered
}

func (p *stagedPipe[T]) IsElementsOrdered() bool {
	return p.elementsOrdered
}

func (p *stagedPipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *stagedPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

func (p *stagedPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.factory.splits) - p.cursor
	if rem <= 0 {
		return 0
	}
	return rem
}

func (p *stagedPipe[T]) IsReadyToRead() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := 0
	for i := p.cursor; i < len(p.factory.splits); i++ {
		if p.factory.splits[i] != nil {
			rem += p.factory.splits[i].elemCount
		}
	}
	return rem
}

func (p *stagedPipe[T]) IsFull() bool {
	return false
}

// diskSplit reads staged elements from an individual split file.
type diskSplit[T any] struct {
	*flowz.MemoryFetcher[T]
	file       *os.File
	gzReader   *gzip.Reader
	reader     *bufio.Reader
	codec      element.Codec[T]
	scratch    []byte
	elemTotal  int
	elemRemain int
	ordered    bool
	closeOnce  sync.Once
	closeErr   error
}

func newDiskSplit[T any](path string, elemTotal int, ordered bool, compressed bool, codec element.Codec[T]) (*diskSplit[T], error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open split file %s: %w", path, err)
	}

	var r io.Reader = f
	var gzReader *gzip.Reader
	if compressed {
		gz, gzErr := gzip.NewReader(f)
		if gzErr != nil {
			_ = f.Close()
			return nil, fmt.Errorf("open gzip reader for %s: %w", path, gzErr)
		}
		gzReader = gz
		r = gzReader
	}

	ds := &diskSplit[T]{
		file:       f,
		gzReader:   gzReader,
		reader:     bufio.NewReader(r),
		codec:      codec,
		elemTotal:  elemTotal,
		elemRemain: elemTotal,
		ordered:    ordered,
	}
	ds.MemoryFetcher = flowz.NewMemoryFetcher(ds.fetch)
	return ds, nil
}

func (d *diskSplit[T]) fetch(ctx context.Context, out []T, max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("disk split fetch context: %w", err)
	}

	n := 0
	for n < max {
		val, _, err := readElement(d.reader, d.codec, &d.scratch)
		if err == io.EOF {
			if n > 0 {
				return n, nil
			}
			return 0, io.EOF
		}
		if err != nil {
			return n, fmt.Errorf("disk split read element: %w", err)
		}
		if out != nil {
			out[n] = val
		}
		n++
		d.elemRemain--
	}

	return n, nil
}

func (d *diskSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Present(d.elemRemain)
}

func (d *diskSplit[T]) IsOrdered() bool {
	return d.ordered
}

func (d *diskSplit[T]) Close() error {
	d.closeOnce.Do(func() {
		if d.gzReader != nil {
			if err := d.gzReader.Close(); err != nil {
				d.closeErr = fmt.Errorf("close gzip reader: %w", err)
			}
		}
		if err := d.file.Close(); err != nil && d.closeErr == nil {
			d.closeErr = fmt.Errorf("close split file: %w", err)
		}
	})
	return d.closeErr
}

// readElement decodes one length-prefixed element from r.
func readElement[T any](r io.Reader, codec element.Codec[T], buf *[]byte) (T, int, error) {
	var zero T
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return zero, 0, err
	}

	length := binary.BigEndian.Uint32(lenBuf[:])
	if int(length) > cap(*buf) {
		*buf = make([]byte, length)
	} else {
		*buf = (*buf)[:length]
	}

	if _, err := io.ReadFull(r, *buf); err != nil {
		return zero, 0, fmt.Errorf("read element payload: %w", err)
	}

	val, err := codec.Decode(*buf)
	if err != nil {
		return zero, 0, fmt.Errorf("decode element: %w", err)
	}
	return val, 4 + int(length), nil
}
