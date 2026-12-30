package flowztkfszwritetable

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
	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/pathz"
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

type writeTablePipe struct {
	flowz.Pipe[*TableFile]
	totalElements atomic.Pointer[int64]
	elementsIn    atomic.Int64
	bytesOut      atomic.Int64
	activeSplits  atomic.Int64
	seenUrls      sync.Map
}

func (w *writeTablePipe) GetMetrics() metric.TelemetrySnapshot {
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

type partitionGroup[T any] struct {
	parts *hivepartz.HiveParts
	items []T
}

type splitWriteTableState[T any] struct {
	splitIndex    int
	uploadedFiles []*TableFile
	cursor        int
	done          bool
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

func computePartitionUrls(base *urlz.Url, parts *hivepartz.HiveParts, fileName string) (*urlz.Url, *pathz.Path, error) {
	filePath, err := pathz.Parse(fileName)
	if err != nil {
		return nil, nil, fmt.Errorf("parse part file name %q: %w", fileName, err)
	}

	if parts == nil || parts.PartsLen() == 0 {
		destUrl, err := base.JoinPath(filePath)
		if err != nil {
			return nil, nil, fmt.Errorf("join base url with %s: %w", filePath, err)
		}
		return destUrl, filePath, nil
	}

	partsPath := parts.Format()
	destUrl, err := base.JoinPath(partsPath, filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("join base url with %s/%s: %w", partsPath, filePath, err)
	}

	relSuffix, err := partsPath.Join(filePath)
	if err != nil {
		return nil, nil, fmt.Errorf("join partition path %s with %s: %w", partsPath, filePath, err)
	}

	return destUrl, relSuffix, nil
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

// New creates a pure pull-based streaming Pipe that consumes elements of type T from in,
// extracts Hive partition keys per element, serializes and uploads partition part files to fsz storage
// under u, and yields *TableFile metadata records downstream.
func New[T any](in flowz.Pipe[T], u *urlz.Url, opts Options[T]) flowz.Pipe[*TableFile] {
	if in == nil {
		panic("flowztkfszwritetable: input pipe must not be nil")
	}
	if u == nil {
		panic("flowztkfszwritetable: destination url must not be nil")
	}

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("writetable[%s]", urlString(u))
	}

	ext := opts.Extension
	if ext == "" {
		ext = ".ndjson"
	} else if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}

	defaultNamer := func(splitIndex int, parts *hivepartz.HiveParts) string {
		return fmt.Sprintf("part-%05d%s", splitIndex, ext)
	}
	namer := opts.Namer
	if namer == nil {
		namer = defaultNamer
	}

	var nextSplitIndex atomic.Int64
	wp := &writeTablePipe{}
	if opts.TotalElements > 0 {
		val := opts.TotalElements
		wp.totalElements.Store(&val)
	} else if tot := in.GetMetrics().TotalElements; tot != nil {
		val := *tot
		wp.totalElements.Store(&val)
	}

	wp.Pipe = flowztktransform.New(in, flowztktransform.Options[T, *TableFile, *splitWriteTableState[T], any]{
		Name: stageName,
		BeginSplits: func(ctx context.Context, pipeState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitWriteTableState[T]]) (int, error) {
			for i := range out {
				idx := int(nextSplitIndex.Add(1) - 1)
				out[i] = flowztktransform.SplitConfig[*splitWriteTableState[T]]{
					ElementTotal: optionalz.Empty[int](),
					State: &splitWriteTableState[T]{
						splitIndex: idx,
					},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[T, *splitWriteTableState[T], any], out []*TableFile) (int, error) {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("writetable emit context: %w", err)
			}
			if len(out) == 0 {
				return 0, nil
			}
			s := state.State
			if s.done {
				return 0, io.EOF
			}

			if s.uploadedFiles == nil {
				wp.activeSplits.Add(1)
				defer wp.activeSplits.Add(-1)

				var groupOrder []*partitionGroup[T]
				groupMap := make(map[string]*partitionGroup[T])

				buf := make([]T, 256)
				for {
					n, err := state.Fetch(ctx, buf, len(buf))
					if n > 0 {
						for i := 0; i < n; i++ {
							item := buf[i]
							var parts *hivepartz.HiveParts
							if opts.Partition != nil {
								p, pErr := opts.Partition(ctx, item)
								if pErr != nil {
									if opts.OnError != nil {
										handledErr := opts.OnError(nil, pErr)
										if handledErr == nil {
											continue
										}
										return 0, fmt.Errorf("writetable split %d partition item: %w", s.splitIndex, handledErr)
									}
									return 0, fmt.Errorf("writetable split %d partition item: %w", s.splitIndex, pErr)
								}
								parts = p
							}
							if parts == nil {
								parts = hivepartz.New()
							}

							key := parts.FormatString()
							g, exists := groupMap[key]
							if !exists {
								g = &partitionGroup[T]{
									parts: parts,
								}
								groupMap[key] = g
								groupOrder = append(groupOrder, g)
							}
							g.items = append(g.items, item)
						}
					}
					if err != nil {
						if errors.Is(err, io.EOF) {
							break
						}
						return 0, fmt.Errorf("writetable split %d fetch: %w", s.splitIndex, err)
					}
				}

				if len(groupOrder) == 0 {
					s.done = true
					return 0, io.EOF
				}

				s.uploadedFiles = make([]*TableFile, 0, len(groupOrder))

				for _, group := range groupOrder {
					if len(group.items) == 0 {
						continue
					}

					fileName := namer(s.splitIndex, group.parts)
					destUrl, relSuffix, err := computePartitionUrls(u, group.parts, fileName)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(nil, err)
							if handledErr == nil {
								continue
							}
							return 0, fmt.Errorf("writetable split %d compute url: %w", s.splitIndex, handledErr)
						}
						return 0, fmt.Errorf("writetable split %d compute url: %w", s.splitIndex, err)
					}

					destUrlStr := urlString(destUrl)
					if prevSplit, loaded := wp.seenUrls.LoadOrStore(destUrlStr, s.splitIndex); loaded {
						dupErr := fmt.Errorf("duplicate destination url %q for split %d (already assigned to split %v)", destUrlStr, s.splitIndex, prevSplit)
						if opts.OnError != nil {
							handledErr := opts.OnError(destUrl, dupErr)
							if handledErr == nil {
								continue
							}
							return 0, fmt.Errorf("writetable split %d: %w", s.splitIndex, handledErr)
						}
						return 0, fmt.Errorf("writetable split %d: %w", s.splitIndex, dupErr)
					}

					serializer, err := resolveSerializer[T](destUrl, opts.Serializer)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(destUrl, err)
							if handledErr == nil {
								continue
							}
							return 0, fmt.Errorf("writetable split %d resolve serializer %s: %w", s.splitIndex, destUrlStr, handledErr)
						}
						return 0, fmt.Errorf("writetable split %d resolve serializer %s: %w", s.splitIndex, destUrlStr, err)
					}

					itemCursor := 0
					items := group.items
					source := func(ctx context.Context, values []T) (int, error) {
						if itemCursor >= len(items) {
							return 0, io.EOF
						}
						toCopy := min(len(values), len(items)-itemCursor)
						copy(values[:toCopy], items[itemCursor:itemCursor+toCopy])
						itemCursor += toCopy
						wp.elementsIn.Add(int64(toCopy))
						return toCopy, nil
					}

					stat, err := uploadFile(ctx, destUrl, opts.Header, serializer, source, &wp.bytesOut)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(destUrl, err)
							if handledErr == nil {
								continue
							}
							return 0, fmt.Errorf("writetable split %d upload %s: %w", s.splitIndex, destUrlStr, handledErr)
						}
						return 0, fmt.Errorf("writetable split %d upload %s: %w", s.splitIndex, destUrlStr, err)
					}

					s.uploadedFiles = append(s.uploadedFiles, &TableFile{
						Stat:   stat,
						Parts:  group.parts,
						Suffix: relSuffix,
					})
				}
			}

			if s.cursor >= len(s.uploadedFiles) {
				s.done = true
				return 0, io.EOF
			}

			toEmit := min(len(out), len(s.uploadedFiles)-s.cursor)
			copy(out[:toEmit], s.uploadedFiles[s.cursor:s.cursor+toEmit])
			s.cursor += toEmit

			if s.cursor >= len(s.uploadedFiles) {
				s.done = true
				return toEmit, io.EOF
			}
			return toEmit, nil
		},
	})

	return wp
}
