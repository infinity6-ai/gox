package flowztkfszreadtable

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// File encapsulates discovered file metadata, parsed Hive partition keys, and relative path suffix.
type File struct {
	Stat   *fsz.FileStat
	Parts  *hivepartz.HiveParts
	Suffix *pathz.Path
}

// Element pairs an individual deserialized item with its source File metadata.
type Element[T any] struct {
	File    *File
	Element T
}

// Options configures the flowztkfszreadtable pipeline stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If empty, defaults to "readtable[" + u.String() + "]".
	Name string

	// BatchSize specifies the maximum batch capacity for discovering files and decoding items.
	// Defaults to 100 for discovery and 256 for item decoding if <= 0.
	BatchSize int

	// Filter optionally controls directory pruning and file inclusion during traversal.
	// - For directories (f.Stat.Typ == fsz.TypDir): return fsz.ErrSkipDir to prune descending into this directory.
	// - For files (f.Stat.Typ == fsz.TypFile): return omit == true to skip reading this file.
	Filter func(ctx context.Context, f *File) (omit bool, err error)

	// Deserial optionally resolves a custom deserializer per file.
	// If nil or returning (nil, nil), defaults to flowzio.ByExt[T](nil, path).
	Deserial func(ctx context.Context, f *File) (*flowzio.Deserializer[T], error)

	// OnError optionally handles errors encountered when opening, resolving, or decoding a file.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances to the next file.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(f *File, err error) error
}
