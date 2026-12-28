// Package registry provides a global thread-safe registry of named task factories for distributed execution.
package registry

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/errorz/must"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// StreamFrameReader reads a length-prefixed data frame from r.
type StreamFrameReader func(r io.Reader) ([]byte, error)

// StreamFrameWriter writes a length-prefixed data frame to w.
type StreamFrameWriter func(w io.Writer, data []byte) error

// TaskFactory is a typed constructor converting an input Pipe[In] into an output Pipe[Out].
type TaskFactory[In, Out any] func(in flowz.Pipe[In]) flowz.Pipe[Out]

// Options configures task registration metadata.
type Options struct {
	// Description provides human-readable documentation for the task.
	Description string
}

// TaskDescriptor provides runtime reflection metadata about a registered task.
type TaskDescriptor struct {
	Name        string
	Description string
	InType      reflect.Type
	OutType     reflect.Type
}

type taskEntry struct {
	descriptor   TaskDescriptor
	factory      any
	invoke       func(inAny any) (any, error)
	streamInvoke func(ctx context.Context, r io.Reader, w io.Writer, rf StreamFrameReader, wf StreamFrameWriter) error
}

var (
	mu    sync.RWMutex
	tasks = make(map[string]*taskEntry)
)

func normalizeName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// RegisterTask registers a named task factory under the global registry.
// Panics if name is empty, factory is nil, or name is already registered.
func RegisterTask[In, Out any](name string, factory func(in flowz.Pipe[In]) flowz.Pipe[Out]) {
	RegisterTaskWithOptions(name, factory, Options{})
}

// RegisterTaskWithOptions registers a named task factory with explicit options.
// Panics if name is empty, factory is nil, or name is already registered.
func RegisterTaskWithOptions[In, Out any](name string, factory func(in flowz.Pipe[In]) flowz.Pipe[Out], opts Options) {
	cleanName := normalizeName(name)
	if cleanName == "" {
		panic("registry: task name cannot be empty")
	}
	if factory == nil {
		panic(fmt.Sprintf("registry: factory for task %q cannot be nil", name))
	}

	var zeroIn In
	var zeroOut Out
	inType := reflect.TypeOf(&zeroIn).Elem()
	outType := reflect.TypeOf(&zeroOut).Elem()

	invoker := func(inAny any) (any, error) {
		inPipe, ok := inAny.(flowz.Pipe[In])
		if !ok {
			return nil, fmt.Errorf("registry: task %q expected input %v, got %T", name, inType, inAny)
		}
		return factory(inPipe), nil
	}

	streamInvoker := func(ctx context.Context, r io.Reader, w io.Writer, rf StreamFrameReader, wf StreamFrameWriter) error {
		inCodec := element.DefaultCodec[In]()
		outCodec := element.DefaultCodec[Out]()

		pw := flowz.NewPipe[In](flowz.BufferOptions{
			MinBytes: 64 * 1024,
			MaxBytes: 10 * 1024 * 1024,
		})
		inPipe := pw.GetPipe()

		var readErr error
		readDone := make(chan struct{})
		go func() {
			defer close(readDone)
			defer pw.Close()

			for {
				data, err := rf(r)
				if err == io.EOF {
					return
				}
				if err != nil {
					readErr = fmt.Errorf("registry: read frame for task %q: %w", name, err)
					return
				}
				val, dErr := inCodec.Decode(data)
				if dErr != nil {
					readErr = fmt.Errorf("registry: decode item for task %q: %w", name, dErr)
					return
				}
				split := flowz.NewSliceSplit([]In{val}, true)
				if _, sErr := pw.SendSplits(ctx, []flowz.Split[In]{split}); sErr != nil {
					readErr = fmt.Errorf("registry: send split for task %q: %w", name, sErr)
					return
				}
			}
		}()

		outPipe := factory(inPipe)

		var flusher http.Flusher
		if f, ok := w.(http.Flusher); ok {
			flusher = f
		}

		splitBuf := make([]flowz.Split[Out], 1)
		elemBuf := make([]Out, 100)
		var writeErr error

		for {
			select {
			case <-ctx.Done():
				return fmt.Errorf("registry: context cancelled for task %q: %w", name, ctx.Err())
			default:
			}

			n, err := outPipe.ReadSplits(ctx, splitBuf)
			if err == io.EOF && n == 0 {
				break
			}
			if err != nil && err != io.EOF {
				writeErr = fmt.Errorf("registry: read splits from outPipe for task %q: %w", name, err)
				break
			}
			if n == 0 {
				continue
			}

			sp := splitBuf[0]
			if err := func() error {
				defer sp.Close()
				for {
					nr, rErr := sp.Read(ctx, elemBuf, len(elemBuf))
					for i := 0; i < nr; i++ {
						encData, eErr := outCodec.Encode(elemBuf[i], nil)
						if eErr != nil {
							return fmt.Errorf("registry: encode item for task %q: %w", name, eErr)
						}
						if wErr := wf(w, encData); wErr != nil {
							return fmt.Errorf("registry: write frame for task %q: %w", name, wErr)
						}
					}
					if flusher != nil {
						flusher.Flush()
					}
					if rErr == io.EOF {
						break
					}
					if rErr != nil {
						return fmt.Errorf("registry: read split items for task %q: %w", name, rErr)
					}
				}
				return nil
			}(); err != nil {
				return err
			}
		}

		<-readDone
		if readErr != nil {
			return readErr
		}
		if writeErr != nil {
			return writeErr
		}
		return nil
	}

	entry := &taskEntry{
		descriptor: TaskDescriptor{
			Name:        cleanName,
			Description: opts.Description,
			InType:      inType,
			OutType:     outType,
		},
		factory:      factory,
		invoke:       invoker,
		streamInvoke: streamInvoker,
	}

	mu.Lock()
	defer mu.Unlock()

	if _, exists := tasks[cleanName]; exists {
		panic(fmt.Sprintf("registry: task %q already registered", cleanName))
	}
	tasks[cleanName] = entry
}

func getTaskEntry(cleanName string) (*taskEntry, bool) {
	mu.RLock()
	defer mu.RUnlock()
	entry, ok := tasks[cleanName]
	return entry, ok
}

// GetTask retrieves a typed task factory by name.
// Returns an error if the task is not registered or if type parameters In and Out do not match.
func GetTask[In, Out any](name string) (func(in flowz.Pipe[In]) flowz.Pipe[Out], error) {
	cleanName := normalizeName(name)

	entry, ok := getTaskEntry(cleanName)
	if !ok {
		return nil, fmt.Errorf("registry: task %q not found", name)
	}

	typedFactory, ok := entry.factory.(func(in flowz.Pipe[In]) flowz.Pipe[Out])
	if !ok {
		var zeroIn In
		var zeroOut Out
		reqIn := reflect.TypeOf(&zeroIn).Elem()
		reqOut := reflect.TypeOf(&zeroOut).Elem()
		return nil, fmt.Errorf("registry: task %q registered with (%v -> %v), but requested with (%v -> %v)",
			name, entry.descriptor.InType, entry.descriptor.OutType, reqIn, reqOut)
	}

	return typedFactory, nil
}

// MustGetTask retrieves a typed task factory by name, panicking on failure.
func MustGetTask[In, Out any](name string) func(in flowz.Pipe[In]) flowz.Pipe[Out] {
	return must.Must(GetTask[In, Out](name))
}

// Invoke executes a registered task dynamically by passing an untyped input flowz.
// The inPipe must implement flowz.Pipe[In] for the task's registered In type.
func Invoke(name string, inPipe any) (any, error) {
	cleanName := normalizeName(name)

	entry, ok := getTaskEntry(cleanName)
	if !ok {
		return nil, fmt.Errorf("registry: task %q not found", name)
	}

	return entry.invoke(inPipe)
}

// InvokeStream executes a registered task via streaming frame I/O.
func InvokeStream(name string, ctx context.Context, r io.Reader, w io.Writer, rf StreamFrameReader, wf StreamFrameWriter) error {
	cleanName := normalizeName(name)

	entry, ok := getTaskEntry(cleanName)
	if !ok {
		return fmt.Errorf("registry: task %q not found", name)
	}

	return entry.streamInvoke(ctx, r, w, rf, wf)
}

// HasTask returns true if a task with the given name is registered.
func HasTask(name string) bool {
	cleanName := normalizeName(name)

	mu.RLock()
	defer mu.RUnlock()

	_, ok := tasks[cleanName]
	return ok
}

// GetDescriptor returns metadata for the registered task.
func GetDescriptor(name string) (TaskDescriptor, error) {
	cleanName := normalizeName(name)

	mu.RLock()
	defer mu.RUnlock()

	entry, ok := tasks[cleanName]
	if !ok {
		return TaskDescriptor{}, fmt.Errorf("registry: task %q not found", name)
	}
	return entry.descriptor, nil
}

// ListTasks returns a sorted list of all registered task names.
func ListTasks() []string {
	mu.RLock()
	defer mu.RUnlock()

	names := make([]string, 0, len(tasks))
	for name := range tasks {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Unregister removes a task from the registry by name. Returns true if the task was found and removed.
func Unregister(name string) bool {
	cleanName := normalizeName(name)

	mu.Lock()
	defer mu.Unlock()

	if _, exists := tasks[cleanName]; exists {
		delete(tasks, cleanName)
		return true
	}
	return false
}

// Reset clears all registered tasks. Intended primarily for test teardown.
func Reset() {
	mu.Lock()
	defer mu.Unlock()
	tasks = make(map[string]*taskEntry)
}
