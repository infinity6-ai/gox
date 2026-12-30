package flowztktmptable

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
)

// Info provides contextual stream metadata for element routing and partition resolution.
type Info struct {
	// Pipe provides metadata regarding the upstream Pipe.
	Pipe flowz.PipeInfo

	// Split provides metadata regarding the current input Split being consumed.
	Split flowz.SplitInfo

	// ElementIndex is the 0-based index of the element within the current input Split.
	ElementIndex int64
}

// Options configures the flowztktmptable staging task.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// Defaults to "tmptable(" + in.GetName() + ")".
	Name string

	// Route extracts Hive partition keys for each element.
	// - Returning (nil, nil) skips and omits the element cleanly.
	// - Returning (parts, nil) with parts.PartsLen() == 0 writes to root unpartitioned files.
	// - Returning (parts, nil) with parts.PartsLen() > 0 writes to formatted Hive partition subdirectories.
	Route func(ctx context.Context, info Info, elem T) (*hivepartz.HiveParts, error)

	// Extension specifies the staged part file extension and compression (e.g. ".ndjson", ".csv", ".ndjson.gz").
	// Defaults to ".ndjson" if omitted.
	Extension string

	// Serializer optionally overrides format and compression serialization.
	// If nil, resolved automatically from Extension via flowzio.ByExt[T](nil, path).
	Serializer *flowzio.Serializer[T]

	// TempDir specifies the root directory for temporary partition files.
	// If empty, defaults to a newly created temporary directory.
	TempDir string

	// BatchSize specifies the buffer capacity per split partition. Defaults to 256 if <= 0.
	BatchSize int

	// MaxConcurrency limits how many worker routines can drain and partition input splits in parallel.
	// If <= 0, unconstrained (scaling with scheduler worker capacity).
	MaxConcurrency flowz.Concurrency

	// OnError optionally handles errors encountered during routing, serialization, or file write.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and execution advances.
	// If OnError returns a non-nil error, execution halts with that error.
	OnError func(u *urlz.Url, err error) error
}

// ElementOptions configures playback of staged partition files into typed records.
type ElementOptions[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// BatchSize specifies the item decode batch capacity. Defaults to 256 if <= 0.
	BatchSize int

	// Filter optionally controls partition directory pruning and file inclusion during traversal.
	// - For directories: return fsz.ErrSkipDir to prune descending into this partition directory.
	// - For files: return omit == true to skip reading this file.
	Filter func(ctx context.Context, f *flowztkfszreadtable.File) (omit bool, err error)

	// OnError optionally handles errors encountered when opening or decoding a file.
	OnError func(f *flowztkfszreadtable.File, err error) error
}

// ChunkOptions configures playback of staged partition files into raw streamable byte chunks.
type ChunkOptions struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// ChunkSize specifies the maximum size of each byte chunk. Defaults to 64KB (65536 bytes) if <= 0.
	ChunkSize int

	// Filter optionally controls partition directory pruning and file inclusion during traversal.
	// - For directories: return fsz.ErrSkipDir to prune descending into this partition directory.
	// - For files: return omit == true to skip reading this file.
	Filter func(ctx context.Context, f *flowztkfszreadtable.File) (omit bool, err error)

	// OnError optionally handles errors encountered when opening or reading a file URL.
	OnError func(u *urlz.Url, err error) error
}
