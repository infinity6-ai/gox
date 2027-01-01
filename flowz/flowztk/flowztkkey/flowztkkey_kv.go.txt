package flowztkkey

import (
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/hashz"
	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
)

// KV models an associative key-value pair.
type KV[K comparable, V any] struct {
	Key   K `json:"key" csv:"key"`
	Value V `json:"value" csv:"value"`
}

// Hash returns a deterministic 64-bit cross-process hash of the key.
func (kv KV[K, V]) Hash() uint64 {
	return hashz.Compute(kv.Key)
}

// Bucket returns a deterministic partition bucket index in [0, numBuckets) based on the key's hash.
func (kv KV[K, V]) Bucket(numBuckets int) int {
	return hashz.Bucket(kv.Hash(), numBuckets)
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

// KeyByOptional conditially attaches an extracted key to each element yielding a Pipe[KV[K, T]].
// Elements where keyFn returns an empty optional are silently filtered out without being allocated as KV pairs.
func KeyByOptional[T any, K comparable](in flowz.Pipe[T], keyFn func(T) optionalz.Optional[K]) flowz.Pipe[KV[K, T]] {
	return flowztkmap.MapOptional(in, func(item T) optionalz.Optional[KV[K, T]] {
		if k, ok := keyFn(item).Get(); ok {
			return optionalz.Present(KV[K, T]{
				Key:   k,
				Value: item,
			})
		}
		return optionalz.Empty[KV[K, T]]()
	})
}
