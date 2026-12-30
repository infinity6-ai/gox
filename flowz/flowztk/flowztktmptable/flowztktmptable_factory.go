package flowztktmptable

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// Factory provides replayable access to staged partition files.
type Factory[T any] interface {
	io.Closer

	// Elements returns a Pipe of typed, decoded records with partition metadata.
	Elements(opts ElementOptions[T]) (flowz.Pipe[flowztkfszreadtable.Element[T]], error)

	// Chunks returns a Pipe of raw streamable byte chunks directly from staged files,
	// bypassing deserialization completely for fast bulk uploads or archiving.
	Chunks(opts ChunkOptions) (flowz.Pipe[flowztkfszreadchunk.Chunk], error)

	// RootUrl returns the file:// URL of the temporary staging directory.
	RootUrl() *urlz.Url

	// TotalElements returns the total count of staged elements across all partitions.
	TotalElements() int64

	// Partitions returns the list of all distinct HiveParts discovered.
	Partitions() []*hivepartz.HiveParts
}

type stagedFile struct {
	path  string
	parts *hivepartz.HiveParts
	stat  *fsz.FileStat
}

type tmpTableFactory[T any] struct {
	mu            sync.Mutex
	rootUrl       *urlz.Url
	tmpDir        string
	extension     string
	totalElements atomic.Int64
	partitions    []*hivepartz.HiveParts
	seenParts     map[string]bool
	files         []stagedFile
	ready         atomic.Bool
	closed        atomic.Bool
}

func newFactory[T any](tmpDir string, ext string) *tmpTableFactory[T] {
	return &tmpTableFactory[T]{
		rootUrl:   urlz.MustParse("file://" + tmpDir),
		tmpDir:    tmpDir,
		extension: ext,
		seenParts: make(map[string]bool),
	}
}

func (f *tmpTableFactory[T]) RootUrl() *urlz.Url {
	return f.rootUrl
}

func (f *tmpTableFactory[T]) TotalElements() int64 {
	return f.totalElements.Load()
}

func (f *tmpTableFactory[T]) Partitions() []*hivepartz.HiveParts {
	f.mu.Lock()
	defer f.mu.Unlock()
	res := make([]*hivepartz.HiveParts, len(f.partitions))
	copy(res, f.partitions)
	return res
}

func (f *tmpTableFactory[T]) recordFile(path string, parts *hivepartz.HiveParts, count int, size uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.totalElements.Add(int64(count))
	key := ""
	if parts != nil {
		key = parts.FormatString()
	}
	if !f.seenParts[key] {
		f.seenParts[key] = true
		if parts != nil {
			f.partitions = append(f.partitions, parts)
		}
	}

	u := urlz.MustParse("file://" + path)
	f.files = append(f.files, stagedFile{
		path:  path,
		parts: parts,
		stat: &fsz.FileStat{
			Typ:  fsz.TypFile,
			Url:  u,
			Size: size,
		},
	})
}

func (f *tmpTableFactory[T]) setReady() {
	f.ready.Store(true)
}

func (f *tmpTableFactory[T]) Close() error {
	if f.closed.Swap(true) {
		return nil
	}
	if f.tmpDir != "" {
		_ = os.RemoveAll(f.tmpDir)
	}
	return nil
}

func (f *tmpTableFactory[T]) Elements(opts ElementOptions[T]) (flowz.Pipe[flowztkfszreadtable.Element[T]], error) {
	if f.closed.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory is closed")
	}
	if !f.ready.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory not ready: staging in progress or failed")
	}

	readOpts := flowztkfszreadtable.Options[T]{
		Name:      opts.Name,
		BatchSize: opts.BatchSize,
		Filter:    opts.Filter,
		OnError:   opts.OnError,
	}
	return flowztkfszreadtable.Read[T](f.rootUrl, readOpts), nil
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

func (f *tmpTableFactory[T]) Chunks(opts ChunkOptions) (flowz.Pipe[flowztkfszreadchunk.Chunk], error) {
	if f.closed.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory is closed")
	}
	if !f.ready.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory not ready: staging in progress or failed")
	}

	f.mu.Lock()
	filesCopy := make([]stagedFile, len(f.files))
	copy(filesCopy, f.files)
	f.mu.Unlock()

	var matchingUrls []*urlz.Url
	ctx := context.Background()

	basePath := f.rootUrl.Path
	for _, sf := range filesCopy {
		if opts.Filter != nil {
			stat := sf.stat
			relSuffix, _ := extractRelativePath(basePath, stat.Url.Path)
			tableFile := &flowztkfszreadtable.File{
				Stat:   stat,
				Parts:  sf.parts,
				Suffix: relSuffix,
			}
			omit, err := opts.Filter(ctx, tableFile)
			if err != nil {
				if opts.OnError != nil {
					hErr := opts.OnError(stat.Url, err)
					if hErr != nil {
						return nil, fmt.Errorf("chunks filter error for %s: %w", stat.Url.String(), hErr)
					}
					continue
				}
				return nil, fmt.Errorf("chunks filter error for %s: %w", stat.Url.String(), err)
			}
			if omit {
				continue
			}
		}
		matchingUrls = append(matchingUrls, sf.stat.Url)
	}

	batchSize := len(matchingUrls)
	if batchSize <= 0 {
		batchSize = 1
	}
	urlPipe := sliceflowz.NewPipe(matchingUrls, batchSize)
	chunkOpts := flowztkfszreadchunk.Options{
		ChunkSize: opts.ChunkSize,
		OnError:   opts.OnError,
	}
	return flowztkfszreadchunk.New(urlPipe, chunkOpts), nil
}
