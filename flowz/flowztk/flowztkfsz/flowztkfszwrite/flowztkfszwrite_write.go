package flowztkfszwrite

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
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

type writePipe struct {
	flowz.Pipe[*fsz.FileStat]
	totalElements atomic.Pointer[int64]
	elementsIn    atomic.Int64
	bytesOut      atomic.Int64
	activeSplits  atomic.Int64
	seenUrls      sync.Map
}

func (w *writePipe) GetMetrics() metric.TelemetrySnapshot {
	snap := w.Pipe.GetMetrics()
	count := w.elementsIn.Load()
	snap.ElementsIn = count
	snap.ElementsOut = count
	snap.BytesOut = w.bytesOut.Load()
	snap.InFlight = w.activeSplits.Load()
	if tot := w.totalElements.Load(); tot != nil {
		val := *tot
		snap.TotalElements = &val
	}
	return snap
}

type splitWriteState[T any] struct {
	splitIndex int
	uploaded   bool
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

func resolveSerializer[T any](file *File[T]) (*flowzio.Serializer[T], error) {
	if file.Serializer != nil {
		return file.Serializer, nil
	}

	if file.Url == nil {
		return nil, fmt.Errorf("file url cannot be nil")
	}

	path := ""
	if file.Url.Path != nil {
		path = file.Url.Path.String()
	}
	if path == "" {
		path = urlString(file.Url)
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

func uploadFile[T any](ctx context.Context, file *File[T], serializer *flowzio.Serializer[T], source flowziospec.Source[T], bytesCounter *atomic.Int64) (*fsz.FileStat, error) {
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

	uploadErr := fsz.Upload(ctx, file.Url, file.Header, pr)
	if uploadErr != nil {
		_ = pr.CloseWithError(uploadErr)
	}
	serialErr := <-errCh

	if uploadErr != nil {
		return nil, fmt.Errorf("upload %s: %w", urlString(file.Url), uploadErr)
	}
	if serialErr != nil {
		return nil, fmt.Errorf("serialize %s: %w", urlString(file.Url), serialErr)
	}

	stat, err := fsz.Stat(ctx, file.Url)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", urlString(file.Url), err)
	}
	return stat, nil
}

// New creates a pure pull-based streaming Pipe that consumes elements of type T from in,
// delegates file naming, metadata, and optional serialization to opts.Split, uploads the serialized
// stream to fsz storage per split, and yields *fsz.FileStat metadata records downstream.
func New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[*fsz.FileStat] {
	if in == nil {
		panic("flowztkfszwrite: input pipe must not be nil")
	}
	if opts.Split == nil {
		panic("flowztkfszwrite: Split function must not be nil")
	}

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("write(%s)", in.GetName())
	}

	var nextSplitIndex atomic.Int64
	wp := &writePipe{}
	if opts.TotalElements > 0 {
		val := opts.TotalElements
		wp.totalElements.Store(&val)
	} else if tot := in.GetMetrics().TotalElements; tot != nil {
		val := *tot
		wp.totalElements.Store(&val)
	}

	wp.Pipe = flowztktransform.New(in, flowztktransform.Options[T, *fsz.FileStat, *splitWriteState[T], any]{
		Name: stageName,
		BeginSplits: func(ctx context.Context, pipeState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitWriteState[T]]) (int, error) {
			for i := range out {
				idx := int(nextSplitIndex.Add(1) - 1)
				out[i] = flowztktransform.SplitConfig[*splitWriteState[T]]{
					ElementTotal: optionalz.Present(1),
					State: &splitWriteState[T]{
						splitIndex: idx,
					},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[T, *splitWriteState[T], any], out []*fsz.FileStat) (int, error) {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("write emit context: %w", err)
			}
			if len(out) == 0 {
				return 0, nil
			}
			s := state.State
			if s.uploaded {
				return 0, io.EOF
			}

			wp.activeSplits.Add(1)
			defer wp.activeSplits.Add(-1)

			var tap []T
			if opts.TapCount > 0 {
				tap = make([]T, 0, opts.TapCount)
				batch := make([]T, min(opts.TapCount, 256))
				for len(tap) < opts.TapCount {
					toRead := min(len(batch), opts.TapCount-len(tap))
					n, err := state.Fetch(ctx, batch[:toRead], toRead)
					if n > 0 {
						tap = append(tap, batch[:n]...)
					}
					if err != nil {
						if errors.Is(err, io.EOF) {
							break
						}
						return 0, fmt.Errorf("write tap fetch: %w", err)
					}
				}
			}

			file, err := opts.Split(ctx, s.splitIndex, tap)
			if err != nil {
				if opts.OnError != nil {
					handledErr := opts.OnError(nil, err)
					if handledErr == nil {
						s.uploaded = true
						return 0, io.EOF
					}
					return 0, fmt.Errorf("write split %d: %w", s.splitIndex, handledErr)
				}
				return 0, fmt.Errorf("write split %d: %w", s.splitIndex, err)
			}

			if file == nil || file.Url == nil {
				s.uploaded = true
				return 0, io.EOF
			}

			destUrl := urlString(file.Url)
			if prevSplit, loaded := wp.seenUrls.LoadOrStore(destUrl, s.splitIndex); loaded {
				dupErr := fmt.Errorf("duplicate destination url %q for split %d (already assigned to split %v)", destUrl, s.splitIndex, prevSplit)
				if opts.OnError != nil {
					handledErr := opts.OnError(file.Url, dupErr)
					if handledErr == nil {
						s.uploaded = true
						return 0, io.EOF
					}
					return 0, fmt.Errorf("write split %d: %w", s.splitIndex, handledErr)
				}
				return 0, fmt.Errorf("write split %d: %w", s.splitIndex, dupErr)
			}

			serializer, err := resolveSerializer(file)
			if err != nil {
				if opts.OnError != nil {
					handledErr := opts.OnError(file.Url, err)
					if handledErr == nil {
						s.uploaded = true
						return 0, io.EOF
					}
					return 0, fmt.Errorf("write resolve serializer %s: %w", urlString(file.Url), handledErr)
				}
				return 0, fmt.Errorf("write resolve serializer %s: %w", urlString(file.Url), err)
			}

			tapCursor := 0
			source := func(ctx context.Context, values []T) (int, error) {
				if tapCursor < len(tap) {
					n := copy(values, tap[tapCursor:])
					tapCursor += n
					wp.elementsIn.Add(int64(n))
					return n, nil
				}
				n, err := state.Fetch(ctx, values, len(values))
				if n > 0 {
					wp.elementsIn.Add(int64(n))
				}
				return n, err
			}

			stat, err := uploadFile(ctx, file, serializer, source, &wp.bytesOut)
			if err != nil {
				if opts.OnError != nil {
					handledErr := opts.OnError(file.Url, err)
					if handledErr == nil {
						s.uploaded = true
						return 0, io.EOF
					}
					return 0, fmt.Errorf("write upload %s: %w", urlString(file.Url), handledErr)
				}
				return 0, fmt.Errorf("write upload %s: %w", urlString(file.Url), err)
			}

			s.uploaded = true
			out[0] = stat
			return 1, io.EOF
		},
	})

	return wp
}
