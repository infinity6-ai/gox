package flowztktmptable

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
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
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/flowz/metric"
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
	ref   PartRef
	path  string
	parts *hivepartz.HiveParts
	stat  *fsz.FileStat
	count int64
}

func (sf *stagedFile) toTableFile(basePath *pathz.Path) *flowztkfszreadtable.File {
	relSuffix, _ := extractRelativePath(basePath, sf.stat.Url.Path)
	return &flowztkfszreadtable.File{
		Stat:   sf.stat,
		Parts:  sf.parts,
		Suffix: relSuffix,
	}
}

type tmpTableFactory[T any] struct {
	mu             sync.Mutex
	rootUrl        *urlz.Url
	tmpDir         string
	extension      string
	totalElements  atomic.Int64
	partitions     []*hivepartz.HiveParts
	seenParts      map[string]bool
	hivePartCounts map[string]int
	filesByRef     map[PartRef]*stagedFile
	allRefs        []PartRef
	ready          atomic.Bool
	closed         atomic.Bool
}

func newFactory[T any](tmpDir string, ext string) *tmpTableFactory[T] {
	return &tmpTableFactory[T]{
		rootUrl:        urlz.MustParse("file://" + tmpDir),
		tmpDir:         tmpDir,
		extension:      ext,
		seenParts:      make(map[string]bool),
		hivePartCounts: make(map[string]int),
		filesByRef:     make(map[PartRef]*stagedFile),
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

func (f *tmpTableFactory[T]) nextPartIndex(hiveKey string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := f.hivePartCounts[hiveKey]
	f.hivePartCounts[hiveKey] = idx + 1
	return idx
}

func (f *tmpTableFactory[T]) recordFile(ref PartRef, path string, parts *hivepartz.HiveParts, count int64, size uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.totalElements.Add(count)
	if !f.seenParts[ref.Hive] {
		f.seenParts[ref.Hive] = true
		if parts != nil {
			f.partitions = append(f.partitions, parts)
		}
	}

	sf := &stagedFile{
		ref:   ref,
		path:  path,
		parts: parts,
		count: count,
		stat: &fsz.FileStat{
			Typ:  fsz.TypFile,
			Url:  urlz.MustParse("file://" + path),
			Size: size,
		},
	}
	f.filesByRef[ref] = sf
	f.allRefs = append(f.allRefs, ref)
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

func (f *tmpTableFactory[T]) discoveredParts() (map[PartRef]PartInfo, map[PartRef]*stagedFile) {
	f.mu.Lock()
	defer f.mu.Unlock()

	discovered := make(map[PartRef]PartInfo, len(f.filesByRef))
	filesCopy := make(map[PartRef]*stagedFile, len(f.filesByRef))

	for ref, sf := range f.filesByRef {
		discovered[ref] = PartInfo{
			Url:      sf.stat.Url,
			Size:     sf.stat.Size,
			Elements: sf.count,
			Parts:    sf.parts,
		}
		filesCopy[ref] = sf
	}
	return discovered, filesCopy
}

func resolveExecutionPlan(ctx context.Context, resplit ResplitFunc, discovered map[PartRef]PartInfo) (map[PartRef][]PartRef, []PartRef, error) {
	var plan map[PartRef][]PartRef
	if resplit == nil {
		plan = make(map[PartRef][]PartRef, len(discovered))
		for ref := range discovered {
			plan[ref] = []PartRef{ref}
		}
	} else {
		resolved, err := resplit(ctx, discovered)
		if err != nil {
			return nil, nil, fmt.Errorf("resplit plan error: %w", err)
		}
		plan = resolved
	}

	targetList := make([]PartRef, 0, len(plan))
	for target := range plan {
		if len(plan[target]) > 0 {
			targetList = append(targetList, target)
		}
	}
	slices.SortFunc(targetList, func(a, b PartRef) int {
		if c := cmp.Compare(a.Hive, b.Hive); c != 0 {
			return c
		}
		return cmp.Compare(a.Index, b.Index)
	})

	return plan, targetList, nil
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

func (f *tmpTableFactory[T]) Elements(opts ElementOptions[T]) (flowz.Pipe[flowztkfszreadtable.Element[T]], error) {
	if f.closed.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory is closed")
	}
	if !f.ready.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory not ready: staging in progress or failed")
	}

	discovered, filesMap := f.discoveredParts()
	ctx := context.Background()

	plan, targetList, err := resolveExecutionPlan(ctx, opts.Resplit, discovered)
	if err != nil {
		return nil, err
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}

	splits := make([]flowz.Split[flowztkfszreadtable.Element[T]], 0, len(targetList))
	for _, target := range targetList {
		srcRefs := plan[target]
		targetFiles := make([]*stagedFile, 0, len(srcRefs))
		for _, r := range srcRefs {
			if sf, ok := filesMap[r]; ok {
				targetFiles = append(targetFiles, sf)
			}
		}
		if len(targetFiles) > 0 {
			splits = append(splits, &elementSplit[T]{
				basePath: f.rootUrl.Path,
				files:    targetFiles,
				itemBuf:  make([]T, batchSize),
				onError:  opts.OnError,
			})
		}
	}

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("tmptable_elements[%s]", f.rootUrl.String())
	}

	return &stagedReplayPipe[flowztkfszreadtable.Element[T]]{
		name:   stageName,
		splits: splits,
	}, nil
}

func (f *tmpTableFactory[T]) Chunks(opts ChunkOptions) (flowz.Pipe[flowztkfszreadchunk.Chunk], error) {
	if f.closed.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory is closed")
	}
	if !f.ready.Load() {
		return nil, fmt.Errorf("flowztktmptable: factory not ready: staging in progress or failed")
	}

	discovered, filesMap := f.discoveredParts()
	ctx := context.Background()

	plan, targetList, err := resolveExecutionPlan(ctx, opts.Resplit, discovered)
	if err != nil {
		return nil, err
	}

	chunkSize := opts.ChunkSize
	if chunkSize <= 0 {
		chunkSize = 64 * 1024
	}

	splits := make([]flowz.Split[flowztkfszreadchunk.Chunk], 0, len(targetList))
	for _, target := range targetList {
		srcRefs := plan[target]
		targetFiles := make([]*stagedFile, 0, len(srcRefs))
		for _, r := range srcRefs {
			if sf, ok := filesMap[r]; ok {
				targetFiles = append(targetFiles, sf)
			}
		}
		if len(targetFiles) > 0 {
			splits = append(splits, &chunkSplit{
				files:     targetFiles,
				chunkSize: chunkSize,
				byteBuf:   make([]byte, chunkSize),
				onError:   opts.OnError,
			})
		}
	}

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("tmptable_chunks[%s]", f.rootUrl.String())
	}

	return &stagedReplayPipe[flowztkfszreadchunk.Chunk]{
		name:   stageName,
		splits: splits,
	}, nil
}

type stagedReplayPipe[T any] struct {
	name    string
	splits  []flowz.Split[T]
	cursor  int
	mu      sync.Mutex
	metrics metric.AtomicMetrics
}

func (p *stagedReplayPipe[T]) GetName() string {
	return p.name
}

func (p *stagedReplayPipe[T]) ReadSplits(ctx context.Context, dst []flowz.Split[T]) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("staged replay pipe read splits: %w", err)
	}
	if len(dst) == 0 {
		return 0, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.cursor >= len(p.splits) {
		p.cursor++
		return 0, io.EOF
	}

	toCopy := min(len(dst), len(p.splits)-p.cursor)
	copy(dst[:toCopy], p.splits[p.cursor:p.cursor+toCopy])
	p.cursor += toCopy
	p.metrics.ElementsOut.Add(int64(toCopy))
	return toCopy, nil
}

func (p *stagedReplayPipe[T]) GetSplitTotal() optionalz.Optional[int] {
	p.mu.Lock()
	defer p.mu.Unlock()
	return optionalz.Present(len(p.splits))
}

func (p *stagedReplayPipe[T]) IsSplitsOrdered() bool {
	return true
}

func (p *stagedReplayPipe[T]) IsSplitsStatic() bool {
	return true
}

func (p *stagedReplayPipe[T]) IsElementsOrdered() bool {
	return true
}

func (p *stagedReplayPipe[T]) IsReadyNewSplits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	rem := len(p.splits) - p.cursor
	if rem <= 0 {
		if p.cursor <= len(p.splits) {
			return 1 // Claim EOF worker
		}
		return 0
	}
	return rem
}

func (p *stagedReplayPipe[T]) IsReadyToRead() int {
	return 0
}

func (p *stagedReplayPipe[T]) IsFull() bool {
	return false
}

func (p *stagedReplayPipe[T]) GetMetrics() metric.TelemetrySnapshot {
	return p.metrics.Snapshot()
}

type elementSplit[T any] struct {
	mu            sync.Mutex
	basePath      *pathz.Path
	files         []*stagedFile
	fileIdx       int
	currentRc     io.ReadCloser
	currentStream flowziospec.StreamDecoder[T]
	currentFile   *flowztkfszreadtable.File
	itemBuf       []T
	closed        bool
	onError       func(f *flowztkfszreadtable.File, err error) error
}

func (s *elementSplit[T]) closeCurrent() {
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

func (s *elementSplit[T]) openFile(ctx context.Context, sf *stagedFile) error {
	s.closeCurrent()

	f, err := os.Open(sf.path)
	if err != nil {
		return fmt.Errorf("open staged file %s: %w", sf.path, err)
	}

	serial, err := flowzio.ByExt[T](nil, sf.path)
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("resolve deserializer for %s: %w", sf.path, err)
	}
	if serial == nil || serial.Deserializer == nil {
		_ = f.Close()
		return fmt.Errorf("no deserializer found for %s", sf.path)
	}

	stream, err := serial.Deserializer.Deserial(f)
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("deserializer stream for %s: %w", sf.path, err)
	}

	s.currentRc = f
	s.currentStream = stream
	s.currentFile = sf.toTableFile(s.basePath)
	return nil
}

func (s *elementSplit[T]) Read(ctx context.Context, out []flowztkfszreadtable.Element[T], max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("element split read: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: element split read max exceeds out length")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, io.EOF
	}

	written := 0
	for written < max {
		if s.currentStream == nil {
			if s.fileIdx >= len(s.files) {
				s.closeCurrent()
				if written > 0 {
					return written, nil
				}
				s.closed = true
				return 0, io.EOF
			}
			sf := s.files[s.fileIdx]
			s.fileIdx++
			if err := s.openFile(ctx, sf); err != nil {
				if s.onError != nil {
					tableFile := sf.toTableFile(s.basePath)
					if hErr := s.onError(tableFile, err); hErr == nil {
						continue
					}
					return written, fmt.Errorf("element split open file: %w", err)
				}
				return written, fmt.Errorf("element split open file: %w", err)
			}
		}

		remaining := max - written
		if len(s.itemBuf) < remaining {
			s.itemBuf = make([]T, remaining)
		}

		n, err := s.currentStream.Read(ctx, s.itemBuf[:remaining])
		for i := 0; i < n; i++ {
			if out != nil {
				out[written] = flowztkfszreadtable.Element[T]{
					File:    s.currentFile,
					Element: s.itemBuf[i],
				}
			}
			written++
		}

		if err != nil {
			s.closeCurrent()
			if errors.Is(err, io.EOF) {
				continue
			}
			if s.onError != nil {
				if hErr := s.onError(s.currentFile, err); hErr == nil {
					continue
				}
				return written, fmt.Errorf("element split decode: %w", err)
			}
			return written, fmt.Errorf("element split decode: %w", err)
		}
	}

	return written, nil
}

func (s *elementSplit[T]) Peek(ctx context.Context, dst []flowztkfszreadtable.Element[T]) (int, error) {
	return 0, nil
}

func (s *elementSplit[T]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *elementSplit[T]) IsOrdered() bool {
	return true
}

func (s *elementSplit[T]) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeCurrent()
	s.closed = true
	return nil
}

type chunkSplit struct {
	mu                 sync.Mutex
	files              []*stagedFile
	fileIdx            int
	chunkSize          int
	byteBuf            []byte
	currentFile        *os.File
	currentUrl         *urlz.Url
	isFinalFileInSplit bool
	closed             bool
	onError            func(u *urlz.Url, err error) error
}

func (s *chunkSplit) closeCurrent() {
	if s.currentFile != nil {
		_ = s.currentFile.Close()
		s.currentFile = nil
	}
	s.currentUrl = nil
}

func (s *chunkSplit) Read(ctx context.Context, out []flowztkfszreadchunk.Chunk, max int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, fmt.Errorf("chunk split read: %w", err)
	}
	if max <= 0 {
		return 0, nil
	}
	if out != nil && max > len(out) {
		panic("flowz: chunk split read max exceeds out length")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return 0, io.EOF
	}

	written := 0
	for written < max {
		if s.currentFile == nil {
			if s.fileIdx >= len(s.files) {
				s.closeCurrent()
				if written > 0 {
					return written, nil
				}
				s.closed = true
				return 0, io.EOF
			}
			sf := s.files[s.fileIdx]
			s.fileIdx++
			f, err := os.Open(sf.path)
			if err != nil {
				if s.onError != nil {
					if hErr := s.onError(sf.stat.Url, err); hErr == nil {
						continue
					}
					return written, fmt.Errorf("chunk split open file: %w", err)
				}
				return written, fmt.Errorf("chunk split open file: %w", err)
			}
			s.currentFile = f
			s.currentUrl = sf.stat.Url
			s.isFinalFileInSplit = (s.fileIdx >= len(s.files))
		}

		if cap(s.byteBuf) < s.chunkSize {
			s.byteBuf = make([]byte, s.chunkSize)
		}
		n, err := s.currentFile.Read(s.byteBuf[:s.chunkSize])
		if n > 0 {
			chunkData := make([]byte, n)
			copy(chunkData, s.byteBuf[:n])

			isLast := false
			if err == io.EOF && s.isFinalFileInSplit {
				isLast = true
			}

			if out != nil {
				out[written] = flowztkfszreadchunk.Chunk{
					Url: s.currentUrl,
					Chunk: flowziochunk.Chunk{
						Data:   chunkData,
						IsLast: isLast,
					},
				}
			}
			written++
		}

		if err != nil {
			s.closeCurrent()
			if errors.Is(err, io.EOF) {
				continue
			}
			if s.onError != nil {
				if hErr := s.onError(s.currentUrl, err); hErr == nil {
					continue
				}
				return written, fmt.Errorf("chunk split read file: %w", err)
			}
			return written, fmt.Errorf("chunk split read file: %w", err)
		}
	}

	return written, nil
}

func (s *chunkSplit) Peek(ctx context.Context, dst []flowztkfszreadchunk.Chunk) (int, error) {
	return 0, nil
}

func (s *chunkSplit) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *chunkSplit) IsOrdered() bool {
	return true
}

func (s *chunkSplit) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeCurrent()
	s.closed = true
	return nil
}
