package flowztkfszwrite

import (
	"context"
	"net/http"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
)

// File encapsulates the destination file target, storage headers, and optional explicit serializer.
type File[T any] struct {
	// Url is the destination URL where the file will be uploaded.
	Url *urlz.Url

	// Header optionally specifies HTTP/storage headers (e.g. Content-Type) sent during upload.
	Header http.Header

	// Serializer optionally overrides format and compression serialization.
	// If nil:
	// - If T is flowziochunk.Chunk, flowztkfszreadchunk.Chunk, or []byte: chunks are written directly,
	//   wrapping any filename extension decorators (such as .gz).
	// - For all other types: resolved automatically via flowzio.ByExt[T](nil, path).
	Serializer *flowzio.Serializer[T]
}

// Options configures the flowztkfszwrite streaming pipeline stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If empty, defaults to "write(" + in.GetName() + ")".
	Name string

	// TapCount specifies how many elements to pre-read from each split before calling Split.
	// Defaults to 0 (no tap, tap slice is nil).
	TapCount int

	// TotalElements optionally informs telemetry observers of the total expected element count.
	// If <= 0, inherited from input pipe if available.
	TotalElements int64

	// Split resolves destination File configuration (Url, Header, Serializer) for each split.
	// It is called with the 0-based splitIndex and the tapped elements (if TapCount > 0).
	// If Split returns nil, or a File with Url == nil, writing for this split is cleanly skipped.
	// Each active split must resolve to a unique destination Url; assigning the same destination Url
	// to multiple splits causes a fail-fast error.
	Split func(ctx context.Context, splitIndex int, tap []T) (*File[T], error)

	// OnError optionally handles errors encountered during split resolution, serialization, upload, or stat.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances to the next split.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
