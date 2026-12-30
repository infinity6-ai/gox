package flowztkfszroute

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

type countingWriter struct {
	w       io.Writer
	counter *atomic.Int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	if n > 0 && c.counter != nil {
		c.counter.Add(int64(n))
	}
	return n, err
}

func urlString(u *urlz.Url) string {
	if u == nil {
		return "<nil>"
	}
	s, err := u.ToString()
	if err == nil {
		return s
	}
	if u.Path != nil {
		return u.Scheme + "://" + u.Host + u.Path.String()
	}
	return u.Scheme + "://" + u.Host
}

func extractDecorators(path string) []flowziospec.WriterDecorator {
	var writerDecs []flowziospec.WriterDecorator
	current := strings.TrimSpace(path)
	for {
		ext := filepath.Ext(current)
		if ext == "" {
			break
		}
		cleanExt := strings.TrimPrefix(ext, ".")
		current = strings.TrimSuffix(current, ext)

		dec, err := flowzio.GetDecoratorByName(cleanExt)
		if err == nil && dec != nil && dec.Writer != nil {
			writerDecs = append(writerDecs, dec.Writer)
			continue
		}
		break
	}
	return writerDecs
}

func makeChunkSerializer[T any](path string) (*flowzio.Serializer[T], error) {
	writerDecs := extractDecorators(path)

	encoder := func(ctx context.Context, source flowziospec.Source[T], w io.Writer) error {
		buf := make([]T, 256)
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			n, err := source(ctx, buf)
			if n > 0 {
				for i := 0; i < n; i++ {
					var data []byte
					switch c := any(buf[i]).(type) {
					case flowziochunk.Chunk:
						data = c.Data
					case flowztkfszreadchunk.Chunk:
						data = c.Data
					case []byte:
						data = c
					case interface{ ChunkData() []byte }:
						data = c.ChunkData()
					}
					if len(data) > 0 {
						if _, writeErr := w.Write(data); writeErr != nil {
							return fmt.Errorf("chunk write failed: %w", writeErr)
						}
					}
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return fmt.Errorf("chunk source read failed: %w", err)
			}
		}
		return nil
	}

	return flowzio.NewSerial[T](encoder, writerDecs...), nil
}

func resolveSerializer[T any](fileUrl *urlz.Url, custom *flowzio.Serializer[T]) (*flowzio.Serializer[T], error) {
	if custom != nil {
		return custom, nil
	}
	if fileUrl == nil {
		return nil, fmt.Errorf("file url cannot be nil")
	}

	path := ""
	if fileUrl.Path != nil {
		path = fileUrl.Path.String()
	}
	if path == "" {
		path = urlString(fileUrl)
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("file url path is empty and no serializer specified")
	}

	var zero T
	switch any(zero).(type) {
	case flowziochunk.Chunk, flowztkfszreadchunk.Chunk, []byte:
		return makeChunkSerializer[T](path)
	default:
		serial, err := flowzio.ByExt[T](nil, path)
		if err != nil {
			return nil, fmt.Errorf("resolve serializer by extension for %q: %w", path, err)
		}
		if serial == nil || serial.Serializer == nil {
			return nil, fmt.Errorf("no serializer found for path %q", path)
		}
		return serial.Serializer, nil
	}
}

func uploadFile[T any](ctx context.Context, destUrl *urlz.Url, header http.Header, serializer *flowzio.Serializer[T], source flowziospec.Source[T], bytesCounter *atomic.Int64) (*fsz.FileStat, error) {
	pr, pw := io.Pipe()
	errCh := make(chan error, 1)

	go func() {
		defer pw.Close()
		var writer io.Writer = pw
		if bytesCounter != nil {
			writer = &countingWriter{w: pw, counter: bytesCounter}
		}
		err := serializer.Serial(ctx, source, writer)
		if err != nil {
			_ = pw.CloseWithError(err)
			errCh <- err
			return
		}
		errCh <- nil
	}()

	uploadErr := fsz.Upload(ctx, destUrl, header, pr)
	if uploadErr != nil {
		_ = pr.CloseWithError(uploadErr)
	}
	serialErr := <-errCh

	if uploadErr != nil {
		return nil, fmt.Errorf("upload %s: %w", urlString(destUrl), uploadErr)
	}
	if serialErr != nil {
		return nil, fmt.Errorf("serialize %s: %w", urlString(destUrl), serialErr)
	}

	stat, err := fsz.Stat(ctx, destUrl)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", urlString(destUrl), err)
	}
	return stat, nil
}

type activeFile[T any] struct {
	url    *urlz.Url
	queue  chan T
	doneCh chan struct{}
	closeQ sync.Once
	err    error
	stat   *fsz.FileStat
}

func (af *activeFile[T]) closeQueue() {
	af.closeQ.Do(func() {
		close(af.queue)
	})
}

func (af *activeFile[T]) run(
	ctx context.Context,
	header http.Header,
	serializer *flowzio.Serializer[T],
	bytesCounter *atomic.Int64,
	activeCounter *atomic.Int64,
	wg *sync.WaitGroup,
) {
	defer wg.Done()
	defer activeCounter.Add(-1)
	defer close(af.doneCh)

	source := func(ctx context.Context, values []T) (int, error) {
		if len(values) == 0 {
			return 0, nil
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case val, ok := <-af.queue:
			if !ok {
				return 0, io.EOF
			}
			values[0] = val
		}
		n := 1
		for n < len(values) {
			select {
			case val, ok := <-af.queue:
				if !ok {
					return n, nil
				}
				values[n] = val
				n++
			default:
				return n, nil
			}
		}
		return n, nil
	}

	stat, err := uploadFile(ctx, af.url, header, serializer, source, bytesCounter)
	if err != nil {
		af.err = err
		return
	}
	af.stat = stat
}

var (
	_ flowz.Pipe[*fsz.FileStat]  = (*routePipe[any])(nil)
	_ flowz.ReadinessAware       = (*routePipe[any])(nil)
	_ flowz.Split[*fsz.FileStat] = (*routeSplit[any])(nil)
)

type routePipe[T any] struct {
	in          flowz.Pipe[T]
	opts        Options[T]
	name        string
	mu          sync.Mutex
	emitted     bool
	eof         bool
	elementsIn  atomic.Int64
	elementsOut atomic.Int64
	bytesOut    atomic.Int64
	activeFiles atomic.Int64
}

func (p *routePipe[T]) GetName() string {
	return p.name
}

func (p *routePipe[T]) GetSplitTotal() optionalz.Optional[int] {
	return optionalz.Present(1)
}

func (p *routePipe[T]) IsSplitsOrdered() bool {
	return true
}

func (p *routePipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *routePipe[T]) IsElementsOrdered() bool {
	return true
}

func (p *routePipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.eof {
		return 0
	}
	return 1
}

func (p *routePipe[T]) IsReadyToRead() int {
	return p.in.IsReadyToRead()
}

func (p *routePipe[T]) IsFull() bool {
	return p.in.IsFull()
}

func (p *routePipe[T]) GetMetrics() metric.TelemetrySnapshot {
	snap := p.in.GetMetrics()
	count := p.elementsIn.Load()
	snap.ElementsIn = count
	snap.ElementsOut = p.elementsOut.Load()
	snap.BytesOut = p.bytesOut.Load()
	snap.InFlight = p.activeFiles.Load()
	snap.TotalElements = nil // Downstream size is unknown until files are statted
	return snap
}

func (p *routePipe[T]) execute(ctx context.Context) ([]*fsz.FileStat, error) {
	cancelCtx, cancel := context.WithCancel(ctx)
	files := make(map[string]*activeFile[T])
	var fileOrder []*activeFile[T]
	var wg sync.WaitGroup

	defer func() {
		cancel()
		for _, af := range files {
			af.closeQueue()
		}
		wg.Wait()
	}()

	var splitBuf [1]flowz.Split[T]
	for {
		if cancelCtx.Err() != nil {
			return nil, cancelCtx.Err()
		}
		n, err := p.in.ReadSplits(cancelCtx, splitBuf[:])
		if err == io.EOF && n == 0 {
			break
		}
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("route read splits: %w", err)
		}
		if n == 0 {
			continue
		}

		split := splitBuf[0]
		elemIndex := int64(0)
		buf := make([]T, p.opts.BatchSize)
		splitDone := false

		for !splitDone {
			if cancelCtx.Err() != nil {
				_ = split.Close()
				return nil, cancelCtx.Err()
			}
			count, rErr := split.Read(cancelCtx, buf, len(buf))
			if count > 0 {
				for i := 0; i < count; i++ {
					elem := buf[i]
					info := Info{
						Pipe:         p.in,
						Split:        split,
						ElementIndex: elemIndex,
					}
					elemIndex++

					destUrl, routeErr := p.opts.Route(cancelCtx, info, elem)
					if routeErr != nil {
						if p.opts.OnError != nil {
							hErr := p.opts.OnError(nil, routeErr)
							if hErr == nil {
								continue
							}
							_ = split.Close()
							return nil, fmt.Errorf("route element at index %d: %w", elemIndex-1, hErr)
						}
						_ = split.Close()
						return nil, fmt.Errorf("route element at index %d: %w", elemIndex-1, routeErr)
					}

					if destUrl == nil || destUrl.String() == "" {
						continue
					}

					urlKey := urlString(destUrl)
					af, exists := files[urlKey]
					if !exists {
						if p.opts.MaxOpenFiles > 0 && len(files) >= p.opts.MaxOpenFiles {
							limitErr := fmt.Errorf("maximum open files limit of %d exceeded for url %s", p.opts.MaxOpenFiles, urlKey)
							if p.opts.OnError != nil {
								hErr := p.opts.OnError(destUrl, limitErr)
								if hErr == nil {
									continue
								}
								_ = split.Close()
								return nil, fmt.Errorf("route max open files: %w", hErr)
							}
							_ = split.Close()
							return nil, fmt.Errorf("route max open files: %w", limitErr)
						}

						headers := make(http.Header)
						if p.opts.Header != nil {
							if hErr := p.opts.Header(cancelCtx, info, destUrl, headers); hErr != nil {
								if p.opts.OnError != nil {
									handledErr := p.opts.OnError(destUrl, hErr)
									if handledErr != nil {
										_ = split.Close()
										return nil, fmt.Errorf("route header %s: %w", urlKey, handledErr)
									}
								} else {
									_ = split.Close()
									return nil, fmt.Errorf("route header %s: %w", urlKey, hErr)
								}
							}
						}

						serializer, sErr := resolveSerializer[T](destUrl, p.opts.Serializer)
						if sErr != nil {
							if p.opts.OnError != nil {
								handledErr := p.opts.OnError(destUrl, sErr)
								if handledErr != nil {
									_ = split.Close()
									return nil, fmt.Errorf("route resolve serializer %s: %w", urlKey, handledErr)
								}
							} else {
								_ = split.Close()
								return nil, fmt.Errorf("route resolve serializer %s: %w", urlKey, sErr)
							}
						}

						af = &activeFile[T]{
							url:    destUrl,
							queue:  make(chan T, p.opts.BatchSize),
							doneCh: make(chan struct{}),
						}
						files[urlKey] = af
						fileOrder = append(fileOrder, af)

						wg.Add(1)
						p.activeFiles.Add(1)
						go af.run(cancelCtx, headers, serializer, &p.bytesOut, &p.activeFiles, &wg)
					}

					select {
					case <-cancelCtx.Done():
						_ = split.Close()
						return nil, cancelCtx.Err()
					case <-af.doneCh:
						uploadErr := af.err
						if uploadErr == nil {
							uploadErr = fmt.Errorf("file upload closed unexpectedly for %s", urlKey)
						}
						if p.opts.OnError != nil {
							hErr := p.opts.OnError(destUrl, uploadErr)
							if hErr != nil {
								_ = split.Close()
								return nil, fmt.Errorf("route send element %s: %w", urlKey, hErr)
							}
							continue
						}
						_ = split.Close()
						return nil, fmt.Errorf("route send element %s: %w", urlKey, uploadErr)
					case af.queue <- elem:
						fmt.Println("")
						p.elementsIn.Add(1)
					}
				}
			}

			if rErr != nil {
				if errors.Is(rErr, io.EOF) {
					splitDone = true
				} else {
					_ = split.Close()
					return nil, fmt.Errorf("route read elements: %w", rErr)
				}
			}
		}
		_ = split.Close()
	}

	for _, af := range fileOrder {
		af.closeQueue()
	}
	wg.Wait()

	var result []*fsz.FileStat
	for _, af := range fileOrder {
		if af.err != nil {
			if p.opts.OnError != nil {
				hErr := p.opts.OnError(af.url, af.err)
				if hErr != nil {
					return nil, fmt.Errorf("route upload %s: %w", urlString(af.url), hErr)
				}
				continue
			}
			return nil, fmt.Errorf("route upload %s: %w", urlString(af.url), af.err)
		}
		if af.stat != nil {
			result = append(result, af.stat)
			p.elementsOut.Add(1)
		}
	}

	return result, nil
}

func (p *routePipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[*fsz.FileStat]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("route read splits: %w", err)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.eof {
		return 0, io.EOF
	}
	if p.emitted {
		p.eof = true
		return 0, io.EOF
	}
	p.emitted = true
	dst[0] = &routeSplit[T]{
		pipe: p,
	}
	return 1, nil
}

type routeSplit[T any] struct {
	mu          sync.Mutex
	pipe        *routePipe[T]
	stats       []*fsz.FileStat
	cursor      int
	initialized bool
	done        bool
}

func (s *routeSplit[T]) ElementTotal() optionalz.Optional[int] {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.initialized {
		return optionalz.Present(len(s.stats) - s.cursor)
	}
	return optionalz.Empty[int]()
}

func (s *routeSplit[T]) IsOrdered() bool {
	return true
}

func (s *routeSplit[T]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stats = nil
	s.done = true
	return nil
}

func (s *routeSplit[T]) Peek(ctx context.Context, dst []*fsz.FileStat) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("route peek: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.done {
		return 0, io.EOF
	}

	if !s.initialized {
		stats, err := s.pipe.execute(ctx)
		if err != nil {
			s.done = true
			return 0, err
		}
		s.stats = stats
		s.initialized = true
		if len(s.stats) == 0 {
			s.done = true
			return 0, io.EOF
		}
	}

	if s.cursor >= len(s.stats) {
		return 0, io.EOF
	}

	toCopy := min(len(dst), len(s.stats)-s.cursor)
	copy(dst[:toCopy], s.stats[s.cursor:s.cursor+toCopy])
	return toCopy, nil
}

func (s *routeSplit[T]) Read(ctx context.Context, out []*fsz.FileStat, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("route read: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: route read max exceeds out length")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.done {
		return 0, io.EOF
	}

	if !s.initialized {
		stats, err := s.pipe.execute(ctx)
		if err != nil {
			s.done = true
			return 0, err
		}
		s.stats = stats
		s.initialized = true
		if len(s.stats) == 0 {
			s.done = true
			return 0, io.EOF
		}
	}

	if s.cursor >= len(s.stats) {
		s.done = true
		return 0, io.EOF
	}

	rem := len(s.stats) - s.cursor
	count := min(max, rem)
	if out != nil {
		copy(out[:count], s.stats[s.cursor:s.cursor+count])
	}
	s.cursor += count

	if out == nil && count < max {
		s.done = true
		return count, io.EOF
	}
	if s.cursor >= len(s.stats) {
		s.done = true
		return count, io.EOF
	}
	return count, nil
}

// New creates a dynamic multi-file routing sink Pipe that consumes elements of type T from in,
// delegates file routing to opts.Route, streams the serialized data to each destination file using
// fsz storage, and yields *fsz.FileStat metadata records downstream once all input splits are drained.
func New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[*fsz.FileStat] {
	if in == nil {
		panic("flowztkfszroute: input pipe must not be nil")
	}
	if opts.Route == nil {
		panic("flowztkfszroute: Route function must not be nil")
	}

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("route(%s)", in.GetName())
	}
	if opts.BatchSize <= 0 {
		opts.BatchSize = 256
	}

	return &routePipe[T]{
		in:   in,
		opts: opts,
		name: stageName,
	}
}
