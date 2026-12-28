package flowztkresplit

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"

	"github.com/infinity6-ai/gox/commonz/hashz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

// Hash returns a RouteFunc that deterministically partitions elements into [0, numSplits) by hashing elem directly.
func Hash[T any](numSplits int) RouteFunc[T] {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}

	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		h, err := hashz.ComputeE(elem)
		if err != nil {
			return 0, fmt.Errorf("resplit hash: %w", err)
		}
		return int(h % uint64(numSplits)), nil
	}
}

// HashKey returns a RouteFunc that extracts key K from elem and deterministically hashes it into [0, numSplits).
func HashKey[T any, K any](numSplits int, keyFn func(T) K) RouteFunc[T] {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}
	if keyFn == nil {
		panic("flowztkresplit: keyFn must not be nil")
	}

	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		key := keyFn(elem)
		h, err := hashz.ComputeE(key)
		if err != nil {
			return 0, fmt.Errorf("resplit hash key: %w", err)
		}
		return int(h % uint64(numSplits)), nil
	}
}

// Balance returns a RouteFunc that evenly distributes elements across [0, numSplits) in round-robin sequence.
func Balance[T any](numSplits int) RouteFunc[T] {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}

	var counter atomic.Uint64
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		idx := int((counter.Add(1) - 1) % uint64(numSplits))
		return idx, nil
	}
}

// Random returns a RouteFunc that randomly assigns elements to a partition in [0, numSplits).
func Random[T any](numSplits int) RouteFunc[T] {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}

	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		return rand.IntN(numSplits), nil
	}
}

// RandomWithSeed returns a RouteFunc that assigns elements to [0, numSplits) using a seeded pseudo-random generator.
func RandomWithSeed[T any](numSplits int, seed uint64) RouteFunc[T] {
	if numSplits <= 0 {
		panic("flowztkresplit: numSplits must be greater than 0")
	}

	var mu sync.Mutex
	rng := rand.New(rand.NewPCG(seed, seed^0x5555555555555555))
	return func(ctx context.Context, split flowz.SplitInfo, elem T) (int, error) {
		mu.Lock()
		idx := rng.IntN(numSplits)
		mu.Unlock()
		return idx, nil
	}
}

// ResplitHash creates a resplit Task partitioning elements using HashKey with keyFn.
func ResplitHash[T any, K any](in flowz.Pipe[T], numSplits int, keyFn func(T) K, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = HashKey(numSplits, keyFn)
	return New(in, numSplits, opts)
}

// ResplitBalance creates a resplit Task evenly distributing elements across numSplits using Balance.
func ResplitBalance[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = Balance[T](numSplits)
	return New(in, numSplits, opts)
}

// ResplitRandom creates a resplit Task distributing elements randomly across numSplits using Random.
func ResplitRandom[T any](in flowz.Pipe[T], numSplits int, opts Options[T]) (*Task[T], flowz.Pipe[T]) {
	opts.Route = Random[T](numSplits)
	return New(in, numSplits, opts)
}
