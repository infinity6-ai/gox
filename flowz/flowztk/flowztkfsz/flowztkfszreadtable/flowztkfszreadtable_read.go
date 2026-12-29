package flowztkfszreadtable

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

type splitReadTableState[T any] struct {
	currentFile   *File
	currentStream flowziospec.StreamDecoder[T]
	currentRc     io.ReadCloser
	itemBuf       []T
}

func (s *splitReadTableState[T]) closeCurrent() {
	if s.currentStream != nil {
		_ = s.currentStream.Close()
		s.currentStream = nil
	}
	if s.currentRc != nil {
		_ = s.currentRc.Close()
		s.currentRc = nil
	}
	s.currentFile = nil
}

func extractRelativePath(base, target *pathz.Path) (*pathz.Path, error) {
	if target == nil {
		return pathz.New(0, nil, false), nil
	}
	if base == nil || base.PartsLen() == 0 {
		return pathz.New(0, target.Parts(), target.HasEndingSlash()), nil
	}
	rel, err := base.ExtractRelative(target)
	if err != nil {
		return pathz.New(0, target.Parts(), target.HasEndingSlash()), nil
	}
	return rel, nil
}

func parseFile(base *pathz.Path, stat *fsz.FileStat) (*File, error) {
	var targetPath *pathz.Path
	if stat != nil && stat.Url != nil && stat.Url.Path != nil {
		targetPath = stat.Url.Path
	}
	relPath, err := extractRelativePath(base, targetPath)
	if err != nil {
		return nil, fmt.Errorf("extract relative path: %w", err)
	}

	parts, suffix, err := hivepartz.Parse(relPath)
	if err != nil {
		parts = hivepartz.New()
		suffix = relPath
	}

	return &File{
		Stat:   stat,
		Parts:  parts,
		Suffix: suffix,
	}, nil
}

func resolveDeserializer[T any](ctx context.Context, f *File, opts Options[T]) (*flowzio.Deserializer[T], error) {
	if opts.Deserial != nil {
		deserial, err := opts.Deserial(ctx, f)
		if err != nil {
			return nil, fmt.Errorf("custom deserializer failed: %w", err)
		}
		if deserial != nil {
			return deserial, nil
		}
	}

	path := ""
	if f != nil && f.Stat != nil && f.Stat.Url != nil && f.Stat.Url.Path != nil {
		path = f.Stat.Url.Path.String()
	}
	if path == "" && f != nil && f.Suffix != nil {
		path = f.Suffix.String()
	}
	if path == "" {
		return nil, fmt.Errorf("file path is empty and no deserializer specified")
	}

	serial, err := flowzio.ByExt[T](nil, path)
	if err != nil {
		return nil, fmt.Errorf("resolve by extension for %q: %w", path, err)
	}
	if serial == nil || serial.Deserializer == nil {
		return nil, fmt.Errorf("no deserializer found for path %q", path)
	}
	return serial.Deserializer, nil
}

func openStream[T any](ctx context.Context, f *File, opts Options[T]) (flowziospec.StreamDecoder[T], io.ReadCloser, error) {
	dfz := deferz.New(ctx)
	defer dfz.Close()

	rc, _, err := fsz.Read(ctx, f.Stat.Url)
	if err != nil {
		return nil, nil, fmt.Errorf("read: %w", err)
	}
	dfz.AddCloserS(rc)

	deserializer, err := resolveDeserializer(ctx, f, opts)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve deserializer: %w", err)
	}

	stream, err := deserializer.Deserial(rc)
	if err != nil {
		return nil, nil, fmt.Errorf("init deserializer: %w", err)
	}

	dfz.Clean()
	return stream, rc, nil
}

func findFiles[T any](u *urlz.Url, opts Options[T]) flowz.Pipe[*File] {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}

	var paginator fsz.Paginator
	var initErr error
	var once sync.Once

	getPaginator := func(ctx context.Context) (fsz.Paginator, error) {
		once.Do(func() {
			if u == nil {
				initErr = fmt.Errorf("readtable: url cannot be nil")
				return
			}
			paginator, initErr = fsz.FindFilter(ctx, u, func(stat *fsz.FileStat) (bool, error) {
				file, err := parseFile(u.Path, stat)
				if err != nil {
					return true, fmt.Errorf("parse file %v: %w", stat.Url, err)
				}

				if stat.Typ == fsz.TypDir {
					if opts.Filter != nil {
						_, err := opts.Filter(ctx, file)
						if err != nil {
							return true, err
						}
					}
					return true, nil
				}

				if opts.Filter != nil {
					omit, err := opts.Filter(ctx, file)
					if err != nil {
						return true, err
					}
					if omit {
						return true, nil
					}
				}
				return false, nil
			})
		})
		return paginator, initErr
	}

	pipeName := "readtable_find"
	if u != nil {
		pipeName = fmt.Sprintf("readtable_find[%s]", u.String())
	}

	return genflowz.New(genflowz.Options[*File, any, any]{
		Name: pipeName,
		EmitElements: func(ctx context.Context, state genflowz.SplitState[any, any], out []*File) (int, error) {
			p, err := getPaginator(ctx)
			if err != nil {
				return 0, fmt.Errorf("init paginator: %w", err)
			}

			max := min(len(out), batchSize)
			stats, err := p.Paginate(ctx, max)
			if err != nil {
				return 0, fmt.Errorf("paginate files: %w", err)
			}

			if len(stats) == 0 {
				return 0, io.EOF
			}

			for i, stat := range stats {
				f, err := parseFile(u.Path, stat)
				if err != nil {
					return i, fmt.Errorf("parse file %v: %w", stat.Url, err)
				}
				out[i] = f
			}

			n := len(stats)
			if n < max {
				return n, io.EOF
			}
			return n, nil
		},
	})
}

// Read creates a pure pull-based streaming Pipe that traverses table files, extracts Hive partition
// metadata, deserializes records into typed Element[T] items, and streams them downstream without
// background goroutines or channel buffers.
func Read[T any](u *urlz.Url, opts Options[T]) flowz.Pipe[Element[T]] {
	filesPipe := findFiles(u, opts)

	pipeName := opts.Name
	if pipeName == "" {
		if u != nil {
			pipeName = fmt.Sprintf("readtable[%s]", u.String())
		} else {
			pipeName = "readtable"
		}
	}

	itemBatchSize := opts.BatchSize
	if itemBatchSize <= 0 {
		itemBatchSize = 256
	}

	return flowztktransform.New(filesPipe, flowztktransform.Options[*File, Element[T], *splitReadTableState[T], any]{
		Name: pipeName,
		BeginSplits: func(ctx context.Context, pipeState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitReadTableState[T]]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[*splitReadTableState[T]]{
					ElementTotal: optionalz.Empty[int](),
					State: &splitReadTableState[T]{
						itemBuf: make([]T, itemBatchSize),
					},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[*File, *splitReadTableState[T], any], out []Element[T]) (int, error) {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("readtable emit context: %w", err)
			}
			s := state.State

			written := 0
			for written < len(out) {
				if err := ctx.Err(); err != nil {
					return written, fmt.Errorf("readtable emit context: %w", err)
				}

				if s.currentStream == nil {
					var fileBuf [1]*File
					n, err := state.Fetch(ctx, fileBuf[:], 1)
					if err == io.EOF && n == 0 {
						if written > 0 {
							return written, nil
						}
						return 0, io.EOF
					}
					if err != nil && err != io.EOF {
						return written, fmt.Errorf("readtable fetch file: %w", err)
					}
					if n == 0 {
						continue
					}

					f := fileBuf[0]
					if f == nil || f.Stat == nil || f.Stat.Url == nil {
						continue
					}

					stream, rc, err := openStream(ctx, f, opts)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(f, err)
							if handledErr == nil {
								continue
							}
							return written, fmt.Errorf("readtable open %v: %w", f.Stat.Url, handledErr)
						}
						return written, fmt.Errorf("readtable open %v: %w", f.Stat.Url, err)
					}

					s.currentFile = f
					s.currentRc = rc
					s.currentStream = stream
				}

				remaining := len(out) - written
				if len(s.itemBuf) < remaining {
					s.itemBuf = make([]T, remaining)
				}

				n, err := s.currentStream.Read(ctx, s.itemBuf[:remaining])
				for i := 0; i < n; i++ {
					out[written] = Element[T]{
						File:    s.currentFile,
						Element: s.itemBuf[i],
					}
					written++
				}

				if err != nil {
					currFile := s.currentFile
					s.closeCurrent()

					if errors.Is(err, io.EOF) {
						continue
					}

					if opts.OnError != nil {
						handledErr := opts.OnError(currFile, err)
						if handledErr == nil {
							continue
						}
						return written, fmt.Errorf("readtable decode %v: %w", currFile.Stat.Url, handledErr)
					}
					return written, fmt.Errorf("readtable decode %v: %w", currFile.Stat.Url, err)
				}
			}
			return written, nil
		},
		CloseSplit: func(ctx context.Context, state flowztktransform.SplitState[*File, *splitReadTableState[T], any]) {
			if state.State != nil {
				state.State.closeCurrent()
			}
		},
	})
}
