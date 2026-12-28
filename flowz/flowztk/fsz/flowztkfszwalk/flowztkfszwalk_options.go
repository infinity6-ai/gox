package flowztkfszwalk

import (
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// Options configures the flowztkfszwalk streaming pipeline stage.
type Options struct {
	// Recursive specifies whether to walk subdirectories recursively.
	Recursive bool

	// BatchSize specifies the maximum number of FileStat elements packed per Split.
	// Defaults to 100 if <= 0.
	BatchSize int

	// BufferSize specifies the internal channel buffer capacity.
	// Defaults to 256 if <= 0.
	BufferSize int

	// Filter optionally inspects items, prunes directories, or stops the walk.
	// - return nil to emit the item into the pipe and continue
	// - return fsz.ErrSkip to skip emitting this item into the pipe and continue
	// - return fsz.ErrSkipDir to skip descending into the directory
	// - return fsz.ErrStop to halt traversal immediately
	Filter fsz.WalkFunc
}
