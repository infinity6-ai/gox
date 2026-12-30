package flowztktmptable

import (
	"cmp"
	"context"
	"slices"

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

// PartRef uniquely identifies a part file within a specific Hive partition.
type PartRef struct {
	// Hive is the formatted Hive partition path (e.g. "tenant=alpha", "year=2026/month=12", or "" for root unpartitioned).
	Hive string

	// Index is the 0-based part file sequence index relative to this partition.
	Index int
}

// PartInfo provides metadata regarding a staged partition part file.
type PartInfo struct {
	// Url is the file:// URL of the staged part file.
	Url *urlz.Url

	// Size is the total byte size of the staged part file.
	Size uint64

	// Elements is the total count of elements written to this part file.
	Elements int64

	// Parts contains the parsed Hive partition keys for this part file.
	Parts *hivepartz.HiveParts
}

// ResplitFunc receives all discovered staged part files mapped by their PartRef,
// and returns an execution plan mapping each target PartRef to an ordered list of source PartRefs.
// Any source PartRef not included in the returned plan is cleanly omitted/pruned from replay.
type ResplitFunc func(ctx context.Context, discovered map[PartRef]PartInfo) (map[PartRef][]PartRef, error)

// ResplitSingleFile returns a ResplitFunc that coalesces all part files of each partition
// into a single target split (Index 0).
func ResplitSingleFile() ResplitFunc {
	return func(ctx context.Context, discovered map[PartRef]PartInfo) (map[PartRef][]PartRef, error) {
		plan := make(map[PartRef][]PartRef)
		for part := range discovered {
			target := PartRef{Hive: part.Hive, Index: 0}
			plan[target] = append(plan[target], part)
		}
		for target := range plan {
			slices.SortFunc(plan[target], func(a, b PartRef) int {
				return cmp.Compare(a.Index, b.Index)
			})
		}
		return plan, nil
	}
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

// ElementOptions configures replay of staged partition files into typed records.
type ElementOptions[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// BatchSize specifies the item decode batch capacity. Defaults to 256 if <= 0.
	BatchSize int

	// Resplit optionally organizes discovered part files into target replay splits.
	// If nil, each discovered PartRef is emitted as an independent split.
	// Any PartRef omitted from the returned plan is skipped.
	Resplit ResplitFunc

	// OnError optionally handles errors encountered when opening or decoding a file.
	OnError func(f *flowztkfszreadtable.File, err error) error
}

// ChunkOptions configures replay of staged partition files into raw streamable byte chunks.
type ChunkOptions struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// ChunkSize specifies the maximum size of each byte chunk. Defaults to 64KB (65536 bytes) if <= 0.
	ChunkSize int

	// Resplit optionally organizes discovered part files into target replay splits.
	// If nil, each discovered PartRef is emitted as an independent split.
	// Any PartRef omitted from the returned plan is skipped.
	Resplit ResplitFunc

	// OnError optionally handles errors encountered when opening or reading a file URL.
	OnError func(u *urlz.Url, err error) error
}
