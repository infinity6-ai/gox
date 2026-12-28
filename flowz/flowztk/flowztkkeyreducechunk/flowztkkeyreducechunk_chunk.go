package flowztkkeyreducechunk

import (
	"cmp"
	"errors"
	"fmt"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreducechunk"
)

var (
	// ErrNilPipe is returned when the input pipe is nil.
	ErrNilPipe = errors.New("flowztkkeyreducechunk: input pipe must not be nil")

	// ErrNilLessKey is returned when LessKey is required but nil.
	ErrNilLessKey = errors.New("flowztkkeyreducechunk: LessKey function is required")

	// ErrNilReduceFunc is returned when reduce function is nil.
	ErrNilReduceFunc = errors.New("flowztkkeyreducechunk: reduce function is required")
)

// New creates a pull-based transform Pipe that divides key-value splits into
// in-memory sorted and locally reduced chunk splits bounded by MaxMemory,
// using natural ordering for K.
func New[K cmp.Ordered, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (flowz.Pipe[flowztkkey.KV[K, V]], error) {
	lessKey := opts.LessKey
	if lessKey == nil {
		lessKey = cmp.Less[K]
	}
	opts.LessKey = lessKey
	return NewCustom(in, opts, reduceFn)
}

// Chunk is an alias for New.
func Chunk[K cmp.Ordered, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (flowz.Pipe[flowztkkey.KV[K, V]], error) {
	return New(in, opts, reduceFn)
}

// NewCustom creates a pull-based transform Pipe for key-value pairs with a custom LessKey function.
func NewCustom[K comparable, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (flowz.Pipe[flowztkkey.KV[K, V]], error) {
	if in == nil {
		return nil, ErrNilPipe
	}
	if opts.LessKey == nil {
		return nil, ErrNilLessKey
	}
	if reduceFn == nil {
		return nil, ErrNilReduceFunc
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("keyreducechunk(%s)", in.GetName())
	}

	pipe, err := flowztkreducechunk.New(in, flowztkreducechunk.Options[flowztkkey.KV[K, V]]{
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
		MaxMemory:   opts.MaxMemory,
		BatchSize:   opts.BatchSize,
		Concurrency: opts.Concurrency,
	})
	if err != nil {
		return nil, fmt.Errorf("create reducechunk: %w", err)
	}
	return pipe, nil
}

// ChunkCustom is an alias for NewCustom.
func ChunkCustom[K comparable, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (flowz.Pipe[flowztkkey.KV[K, V]], error) {
	return NewCustom(in, opts, reduceFn)
}
