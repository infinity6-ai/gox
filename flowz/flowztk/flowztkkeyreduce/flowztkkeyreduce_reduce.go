package flowztkkeyreduce

import (
	"cmp"
	"errors"
	"fmt"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreduce"
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztkkeyreduce: input pipe must not be nil")

	// ErrNilLessKey is returned when LessKey is required but nil.
	ErrNilLessKey = errors.New("flowztkkeyreduce: LessKey function is required")

	// ErrNilReduceFunc is returned when reduce function is nil.
	ErrNilReduceFunc = errors.New("flowztkkeyreduce: reduce function is required")
)

// Task aliases the underlying flowztkreduce Task instantiated for KV pairs.
type Task[K comparable, V any] = flowztkreduce.Task[flowztkkey.KV[K, V]]

// New constructs an external key reduction Task and its companion reduced output Pipe
// using natural ordering for K.
func New[K cmp.Ordered, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (*Task[K, V], flowz.Pipe[flowztkkey.KV[K, V]], error) {
	lessKey := opts.LessKey
	if lessKey == nil {
		lessKey = cmp.Less[K]
	}
	opts.LessKey = lessKey
	return NewCustom(in, opts, reduceFn)
}

// Reduce is an alias for New.
func Reduce[K cmp.Ordered, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (*Task[K, V], flowz.Pipe[flowztkkey.KV[K, V]], error) {
	return New(in, opts, reduceFn)
}

// NewCustom constructs an external key reduction Task and its companion reduced output Pipe
// using a custom LessKey function.
func NewCustom[K comparable, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (*Task[K, V], flowz.Pipe[flowztkkey.KV[K, V]], error) {
	if in == nil {
		return nil, nil, ErrNilPipe
	}
	if opts.LessKey == nil {
		return nil, nil, ErrNilLessKey
	}
	if reduceFn == nil {
		return nil, nil, ErrNilReduceFunc
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("keyreduce(%s)", in.GetName())
	}

	task, pipe, err := flowztkreduce.New(in, flowztkreduce.Options[flowztkkey.KV[K, V]]{
		Name: name,
		Less: func(a, b flowztkkey.KV[K, V]) bool {
			return opts.LessKey(a.Key, b.Key)
		},
		Equal: func(a, b flowztkkey.KV[K, V]) bool {
			return a.Key == b.Key
		},
		Reduce: func(a, b flowztkkey.KV[K, V]) flowztkkey.KV[K, V] {
			return flowztkkey.KV[K, V]{
				Key:   a.Key,
				Value: reduceFn(a.Value, b.Value),
			}
		},
		MaxMemory:      opts.MaxMemory,
		DisableDisk:    opts.DisableDisk,
		TempDir:        opts.TempDir,
		Codec:          opts.Codec,
		BatchSize:      opts.BatchSize,
		MaxConcurrency: opts.MaxConcurrency,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create reduce task: %w", err)
	}
	return task, pipe, nil
}

// ReduceCustom is an alias for NewCustom.
func ReduceCustom[K comparable, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (*Task[K, V], flowz.Pipe[flowztkkey.KV[K, V]], error) {
	return NewCustom(in, opts, reduceFn)
}
