package flowztkkey

import (
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
)

// KV models an associative key-value pair.
type KV[K comparable, V any] struct {
	Key   K `json:"key" csv:"key"`
	Value V `json:"value" csv:"value"`
}

// ByteSize estimates the memory footprint of KV for byte-budgeted pipe buffers.
func (kv KV[K, V]) ByteSize() int {
	return element.SizeOf(kv.Key) + element.SizeOf(kv.Value)
}

// KeyBy attaches an extracted key to each element yielding a Pipe[KV[K, T]].
func KeyBy[T any, K comparable](in flowz.Pipe[T], keyFn func(T) K) flowz.Pipe[KV[K, T]] {
	return flowztkmap.Map(in, func(item T) KV[K, T] {
		return KV[K, T]{
			Key:   keyFn(item),
			Value: item,
		}
	})
}
