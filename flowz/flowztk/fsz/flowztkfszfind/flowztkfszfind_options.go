package flowztkfszfind

import (
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// Options configures the flowztkfszfind streaming pipeline stage.
type Options struct {
	// BatchSize specifies the maximum number of FileStat elements packed per Split.
	// Defaults to 100 if <= 0.
	BatchSize int

	// Filter optionally controls item emission and subtree pruning.
	// - omit: if true, the item is not emitted into the pipe.
	// - err: return nil to proceed, fsz.ErrSkipDir to skip descending into a directory, or fsz.ErrStop to halt traversal.
	Filter func(stat *fsz.FileStat) (omit bool, err error)
}
