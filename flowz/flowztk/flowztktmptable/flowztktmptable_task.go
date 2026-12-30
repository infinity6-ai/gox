package flowztktmptable

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

var (
	_ task.Task = (*Task[any])(nil)
)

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

func resolveSerializer[T any](ext string, custom *flowzio.Serializer[T]) (*flowzio.Serializer[T], error) {
	if custom != nil {
		return custom, nil
	}
	var zero T
	switch any(zero).(type) {
	case flowziochunk.Chunk, flowztkfszreadchunk.Chunk, []byte:
		return makeChunkSerializer[T](ext)
	default:
		serial, err := flowzio.ByExt[T](nil, "file"+ext)
		if err != nil {
			return nil, fmt.Errorf("resolve serializer by extension %q: %w", ext, err)
		}
		if serial == nil || serial.Serializer == nil {
			return nil, fmt.Errorf("no serializer found for extension %q", ext)
		}
		return serial.Serializer, nil
	}
}

type partitionGroup[T any] struct {
	parts *hivepartz.HiveParts
	items []T
}

// Task coordinates staging pipe elements into Hive partition files.
type Task[T any] struct {
	task.Base
	inPipe         flowz.Pipe[T]
	opts           Options[T]
	factory        *tmpTableFactory[T]
	serializer     *flowzio.Serializer[T]
	extension      string
	maxConcurrency flowz.Concurrency
	mu             sync.Mutex
	seq            int
	failed         bool
	metrics        metric.AtomicMetrics
}

// New creates a runnable tmptable Task and its companion replayable Factory.
func New[T any](in flowz.Pipe[T], opts Options[T]) (*Task[T], Factory[T], error) {
	if in == nil {
		return nil, nil, fmt.Errorf("flowztktmptable: input pipe must not be nil")
	}
	if opts.Route == nil {
		return nil, nil, fmt.Errorf("flowztktmptable: Route function must not be nil")
	}

	ext := opts.Extension
	if ext == "" {
		ext = ".ndjson"
	} else if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}

	tmpDir := opts.TempDir
	if tmpDir == "" {
		tmpDir = filez.CreateTempDir("flowztktmptable")
	} else {
		if err := filez.CreateParentDirs(filepath.Join(tmpDir, "dummy")); err != nil {
			return nil, nil, fmt.Errorf("create tmptable root dir %s: %w", tmpDir, err)
		}
	}

	serializer, err := resolveSerializer[T](ext, opts.Serializer)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve serializer for %s: %w", ext, err)
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}
	opts.BatchSize = batchSize

	stageName := opts.Name
	if stageName == "" {
		stageName = fmt.Sprintf("tmptable(%s)", in.GetName())
	}

	fact := newFactory[T](tmpDir, ext)

	t := &Task[T]{
		inPipe:         in,
		opts:           opts,
		factory:        fact,
		serializer:     serializer,
		extension:      ext,
		maxConcurrency: opts.MaxConcurrency,
	}
	t.SetName(stageName)

	return t, fact, nil
}

// Stage is a one-line execution helper that registers a Task on in, runs the scheduler, and returns the Factory.
func Stage[T any](ctx context.Context, in flowz.Pipe[T], opts Options[T], schedOpts scheduler.Options) (Factory[T], error) {
	taskStage, factory, err := New(in, opts)
	if err != nil {
		return nil, fmt.Errorf("create tmptable task: %w", err)
	}

	sched := scheduler.New(schedOpts)
	sched.Register(taskStage)
	if err := sched.Run(ctx); err != nil {
		_ = factory.Close()
		return nil, fmt.Errorf("stage run: %w", err)
	}

	return factory, nil
}

// RoutineDemand advertises worker demand to the scheduler based on upstream readiness.
func (t *Task[T]) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing || t.inPipe == nil {
		return 0
	}

	t.mu.Lock()
	failed := t.failed
	t.mu.Unlock()
	if failed {
		return 0
	}

	active := t.ActiveRoutines()
	ready := t.inPipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := t.inPipe.GetSplitTotal().Get(); known && count == 0 && active == 0 {
			return 1
		}
		return 0
	}

	target := t.maxConcurrency.Get(1, ready)
	demand := target - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *Task[T]) claimNextSplit(ctx context.Context) (flowz.Split[T], int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.failed {
		return nil, 0, io.EOF
	}

	var splitBuf [1]flowz.Split[T]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return nil, 0, io.EOF
	}
	if err != nil && err != io.EOF {
		t.failed = true
		return nil, 0, fmt.Errorf("read upstream splits: %w", err)
	}
	if n == 0 {
		return nil, 0, nil
	}

	seq := t.seq
	t.seq++
	return splitBuf[0], seq, nil
}

// RunOne pulls one input split, partitions elements via opts.Route, and writes to split-scoped part files.
func (t *Task[T]) RunOne(ctx context.Context) error {
	split, splitIndex, err := t.claimNextSplit(ctx)
	if err != nil {
		return err
	}
	if split == nil {
		return nil
	}
	defer split.Close()

	localGroups := make(map[string]*partitionGroup[T])
	elemIndex := int64(0)
	buf := make([]T, t.opts.BatchSize)

	for {
		if err := ctx.Err(); err != nil {
			return ctx.Err()
		}

		count, rErr := split.Read(ctx, buf, len(buf))
		if count > 0 {
			for i := 0; i < count; i++ {
				elemItem := buf[i]
				info := Info{
					Pipe:         t.inPipe,
					Split:        split,
					ElementIndex: elemIndex,
				}
				elemIndex++

				parts, routeErr := t.opts.Route(ctx, info, elemItem)
				if routeErr != nil {
					if t.opts.OnError != nil {
						hErr := t.opts.OnError(nil, routeErr)
						if hErr == nil {
							continue
						}
						t.mu.Lock()
						t.failed = true
						t.mu.Unlock()
						return fmt.Errorf("route error at element %d: %w", elemIndex-1, hErr)
					}
					t.mu.Lock()
					t.failed = true
					t.mu.Unlock()
					return fmt.Errorf("route error at element %d: %w", elemIndex-1, routeErr)
				}

				if parts == nil {
					// Cleanly skip
					continue
				}

				key := parts.FormatString()
				grp, exists := localGroups[key]
				if !exists {
					grp = &partitionGroup[T]{
						parts: parts,
					}
					localGroups[key] = grp
				}
				grp.items = append(grp.items, elemItem)
				t.metrics.ElementsIn.Add(1)
			}
		}

		if rErr != nil {
			if errors.Is(rErr, io.EOF) {
				break
			}
			t.mu.Lock()
			t.failed = true
			t.mu.Unlock()
			return fmt.Errorf("read split %d: %w", splitIndex, rErr)
		}
	}

	// Write each partition group to its own split-scoped file
	for _, grp := range localGroups {
		if len(grp.items) == 0 {
			continue
		}

		partsKey := grp.parts.FormatString()
		partIdx := t.factory.nextPartIndex(partsKey)

		destDir := t.factory.tmpDir
		if grp.parts.PartsLen() > 0 {
			destDir = filepath.Join(t.factory.tmpDir, partsKey)
		}

		if err := os.MkdirAll(destDir, 0755); err != nil {
			t.mu.Lock()
			t.failed = true
			t.mu.Unlock()
			return fmt.Errorf("create partition dir %s: %w", destDir, err)
		}

		fileName := fmt.Sprintf("part-%05d%s", partIdx, t.extension)
		filePath := filepath.Join(destDir, fileName)

		f, err := os.Create(filePath)
		if err != nil {
			t.mu.Lock()
			t.failed = true
			t.mu.Unlock()
			return fmt.Errorf("create partition file %s: %w", filePath, err)
		}

		itemCursor := 0
		items := grp.items
		source := func(ctx context.Context, values []T) (int, error) {
			if itemCursor >= len(items) {
				return 0, io.EOF
			}
			toCopy := min(len(values), len(items)-itemCursor)
			copy(values[:toCopy], items[itemCursor:itemCursor+toCopy])
			itemCursor += toCopy
			return toCopy, nil
		}

		if err := t.serializer.Serial(ctx, source, f); err != nil {
			_ = f.Close()
			t.mu.Lock()
			t.failed = true
			t.mu.Unlock()
			return fmt.Errorf("serialize partition file %s: %w", filePath, err)
		}

		fi, err := f.Stat()
		var size uint64
		if err == nil && fi != nil {
			size = uint64(fi.Size())
		}
		_ = f.Close()

		partRef := PartRef{
			Hive:  partsKey,
			Index: partIdx,
		}
		t.factory.recordFile(partRef, filePath, grp.parts, int64(len(items)), size)
		t.metrics.ElementsOut.Add(int64(len(items)))
		t.metrics.BytesOut.Add(int64(size))
	}

	return nil
}

// RunFinalize marks the staged Factory as ready for replay.
func (t *Task[T]) RunFinalize(ctx context.Context) error {
	t.mu.Lock()
	failed := t.failed
	t.mu.Unlock()
	if failed {
		return fmt.Errorf("flowztktmptable: staging failed")
	}

	t.factory.setReady()
	return nil
}

// StageSnapshot returns telemetry information for the staging stage.
func (t *Task[T]) StageSnapshot() metric.StageSnapshot {
	snap := t.metrics.Snapshot()
	return metric.NewStageSnapshot(t.Name(), snap)
}
