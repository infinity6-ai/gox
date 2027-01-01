package flowztkkeyreduce

import (
	"fmt"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreduce"
)

// Task aliases the underlying flowztkreduce Task instantiated for KV pairs.
type Task[K comparable, V any] = flowztkreduce.Task[flowztkkey.KV[K, V]]

// New constructs an external key reduction Task and its companion reduced output Pipe.
// If opts.LessKey is nil, natural ordering is used for standard ordered key types.
func New[K comparable, V any](
	in flowz.Pipe[flowztkkey.KV[K, V]],
	opts Options[K, V],
	reduceFn func(V, V) V,
) (*Task[K, V], flowz.Pipe[flowztkkey.KV[K, V]], error) {
	if in == nil {
		return nil, nil, fmt.Errorf("flowztkkeyreduce: input pipe must not be nil")
	}
	if reduceFn == nil {
		return nil, nil, fmt.Errorf("flowztkkeyreduce: reduce function is required")
	}

	lessKey := opts.LessKey
	if lessKey == nil {
		lessKey = defaultLessKey[K]()
		if lessKey == nil {
			var zero K
			return nil, nil, fmt.Errorf("flowztkkeyreduce: LessKey function is required for non-ordered key type %T", zero)
		}
	}

	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("keyreduce(%s)", in.GetName())
	}

	task, pipe, err := flowztkreduce.New(in, flowztkreduce.Options[flowztkkey.KV[K, V]]{
		Name: name,
		Less: func(a, b flowztkkey.KV[K, V]) bool {
			return lessKey(a.Key, b.Key)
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

func defaultLessKey[K comparable]() func(a, b K) bool {
	var zero K
	switch (any)(zero).(type) {
	case string:
		return func(a, b K) bool { return (any)(a).(string) < (any)(b).(string) }
	case int:
		return func(a, b K) bool { return (any)(a).(int) < (any)(b).(int) }
	case int64:
		return func(a, b K) bool { return (any)(a).(int64) < (any)(b).(int64) }
	case int32:
		return func(a, b K) bool { return (any)(a).(int32) < (any)(b).(int32) }
	case int16:
		return func(a, b K) bool { return (any)(a).(int16) < (any)(b).(int16) }
	case int8:
		return func(a, b K) bool { return (any)(a).(int8) < (any)(b).(int8) }
	case uint:
		return func(a, b K) bool { return (any)(a).(uint) < (any)(b).(uint) }
	case uint64:
		return func(a, b K) bool { return (any)(a).(uint64) < (any)(b).(uint64) }
	case uint32:
		return func(a, b K) bool { return (any)(a).(uint32) < (any)(b).(uint32) }
	case uint16:
		return func(a, b K) bool { return (any)(a).(uint16) < (any)(b).(uint16) }
	case uint8:
		return func(a, b K) bool { return (any)(a).(uint8) < (any)(b).(uint8) }
	case uintptr:
		return func(a, b K) bool { return (any)(a).(uintptr) < (any)(b).(uintptr) }
	case float64:
		return func(a, b K) bool { return (any)(a).(float64) < (any)(b).(float64) }
	case float32:
		return func(a, b K) bool { return (any)(a).(float32) < (any)(b).(float32) }
	}
	return nil
}
