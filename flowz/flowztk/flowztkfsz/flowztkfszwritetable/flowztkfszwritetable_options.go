package flowztkfszwritetable

import (
	"context"
	"net/http"

	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// TableFile encapsulates an uploaded partition part file, its parsed Hive partition keys,
// and its relative path suffix with respect to the table root URL.
type TableFile struct {
	// Stat contains metadata for the uploaded file in fsz storage.
	Stat *fsz.FileStat

	// Parts contains the parsed Hive partition keys for this file.
	// If unpartitioned, Parts is non-nil with PartsLen() == 0.
	Parts *hivepartz.HiveParts

	// Suffix is the relative path of this file with respect to the table root URL.
	Suffix *pathz.Path
}

// Options configures the flowztkfszwritetable streaming pipeline stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If empty, defaults to "writetable[" + u.String() + "]".
	Name string

	// TotalElements optionally informs telemetry observers of the total expected element count.
	// If <= 0, inherited from input pipe if available.
	TotalElements int64

	// Extension specifies the output part file extension and compression (e.g. ".ndjson.gz", ".csv", ".parquet").
	// If empty, defaults to ".ndjson".
	Extension string

	// Partition optionally extracts Hive partition keys per item.
	// If nil, items are written to unpartitioned part files under the root destination URL.
	Partition func(ctx context.Context, item T) (*hivepartz.HiveParts, error)

	// Namer optionally customizes the part file name within its partition directory.
	// splitIndex is the 0-based index of the upstream split; parts contains the Hive partition keys for this file.
	// If nil, defaults to fmt.Sprintf("part-%05d%s", splitIndex, ext).
	Namer func(splitIndex int, parts *hivepartz.HiveParts) string

	// Header optionally specifies HTTP/storage headers (e.g. Content-Type) sent during upload.
	Header http.Header

	// Serializer optionally overrides format and compression serialization.
	// If nil:
	// - If T is flowziochunk.Chunk, flowztkfszreadchunk.Chunk, or []byte: chunks are written directly,
	//   wrapping any filename extension decorators (such as .gz).
	// - For all other types: resolved automatically via flowzio.ByExt[T](nil, path).
	Serializer *flowzio.Serializer[T]

	// OnError optionally handles errors encountered during partition resolution, serialization, upload, or stat.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
