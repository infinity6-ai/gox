package flowztksortkway

import (
	"container/heap"
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransformn"
)

// Options configures streaming K-Way merge of pre-sorted streams.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// Less reports whether element a should be ordered before element b.
	Less func(a, b T) bool

	// BatchSize specifies chunk size pulled from each branch when refilling.
	// Defaults to 64 if <= 0.
	BatchSize int
}

// KWayMergeOptions is an alias for Options to maintain naming consistency.
type KWayMergeOptions[T any] = Options[T]

type heapEntry[T any] struct {
	val    T
	branch int
}

type kWayHeap[T any] struct {
	entries []heapEntry[T]
	less    func(a, b T) bool
}

func (h kWayHeap[T]) Len() int           { return len(h.entries) }
func (h kWayHeap[T]) Less(i, j int) bool { return h.less(h.entries[i].val, h.entries[j].val) }
func (h kWayHeap[T]) Swap(i, j int)      { h.entries[i], h.entries[j] = h.entries[j], h.entries[i] }
func (h *kWayHeap[T]) Push(x any)        { h.entries = append(h.entries, x.(heapEntry[T])) }
func (h *kWayHeap[T]) Pop() any {
	old := h.entries
	n := len(old)
	x := old[n-1]
	h.entries = old[0 : n-1]
	return x
}

type kWaySplitState[T any] struct {
	h         kWayHeap[T]
	buffers   [][]T
	cursors   []int
	counts    []int
	branchEOF []bool
	primed    bool
}

func (s *kWaySplitState[T]) nextBranchItem(ctx context.Context, fetch flowz.Fetch[T], b int, batchSize int) (T, bool, error) {
	var zero T
	if s.cursors[b] < s.counts[b] {
		item := s.buffers[b][s.cursors[b]]
		s.cursors[b]++
		return item, true, nil
	}

	if s.branchEOF[b] {
		return zero, false, io.EOF
	}

	n, err := fetch(ctx, s.buffers[b], batchSize)
	if n > 0 {
		s.counts[b] = n
		s.cursors[b] = 1
		item := s.buffers[b][0]
		if err == io.EOF {
			s.branchEOF[b] = true
		}
		return item, true, nil
	}

	if err == io.EOF {
		s.branchEOF[b] = true
		return zero, false, io.EOF
	}
	if err != nil {
		return zero, false, fmt.Errorf("kway refill branch %d: %w", b, err)
	}

	return zero, false, nil
}

// Merge merges multiple pre-sorted input pipes into a single globally sorted Pipe
// using a min-heap in O(N log K) time and O(K * batchSize) memory.
func Merge[T any](inputs []flowz.Pipe[T], opts Options[T]) flowz.Pipe[T] {
	if len(inputs) == 0 {
		return flowztktransformn.New([]flowz.Pipe[T]{}, flowztktransformn.Options[T, T, any, any]{
			Name: opts.Name,
		})
	}
	if len(inputs) == 1 {
		return inputs[0]
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 64
	}

	k := len(inputs)
	name := opts.Name
	if name == "" {
		name = fmt.Sprintf("kway_merge[%d]", k)
	}

	transformOpts := flowztktransformn.Options[T, T, *kWaySplitState[T], any]{
		Name:      name,
		Readiness: flowztktransformn.ReadinessAny,
		BeginSplits: func(ctx context.Context, pState flowztktransformn.PipeState[any], in [][]flowz.SplitInfo, out []flowztktransformn.SplitConfig[*kWaySplitState[T]]) (int, error) {
			for i := range out {
				st := &kWaySplitState[T]{
					h: kWayHeap[T]{
						entries: make([]heapEntry[T], 0, k),
						less:    opts.Less,
					},
					buffers:   make([][]T, k),
					cursors:   make([]int, k),
					counts:    make([]int, k),
					branchEOF: make([]bool, k),
				}
				for b := 0; b < k; b++ {
					st.buffers[b] = make([]T, batchSize)
				}
				out[i] = flowztktransformn.SplitConfig[*kWaySplitState[T]]{
					State: st,
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransformn.SplitState[T, *kWaySplitState[T], any], out []T) (int, error) {
			s := state.State
			if len(out) == 0 {
				return 0, nil
			}

			// Prime the heap on first call by pulling 1 initial item from each branch
			if !s.primed {
				heap.Init(&s.h)
				for b := 0; b < len(state.Fetches); b++ {
					val, ok, err := s.nextBranchItem(ctx, state.Fetches[b], b, batchSize)
					if ok {
						heap.Push(&s.h, heapEntry[T]{val: val, branch: b})
					} else if err != nil && err != io.EOF {
						return 0, fmt.Errorf("kway prime branch %d: %w", b, err)
					}
				}
				s.primed = true
			}

			written := 0
			for written < len(out) && s.h.Len() > 0 {
				top := heap.Pop(&s.h).(heapEntry[T])
				out[written] = top.val
				written++

				// Refill from the branch that yielded the top item
				nextVal, ok, err := s.nextBranchItem(ctx, state.Fetches[top.branch], top.branch, batchSize)
				if ok {
					heap.Push(&s.h, heapEntry[T]{val: nextVal, branch: top.branch})
				} else if err != nil && err != io.EOF {
					return written, fmt.Errorf("kway advance branch %d: %w", top.branch, err)
				}
			}

			if s.h.Len() == 0 {
				if written > 0 {
					return written, nil
				}
				return 0, io.EOF
			}

			return written, nil
		},
	}

	return flowztktransformn.New(inputs, transformOpts)
}

// KWayMerge is an alias for Merge.
func KWayMerge[T any](inputs []flowz.Pipe[T], opts Options[T]) flowz.Pipe[T] {
	return Merge(inputs, opts)
}
