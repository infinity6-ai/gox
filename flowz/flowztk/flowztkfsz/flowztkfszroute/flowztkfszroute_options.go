package flowztkfszroute

import (
	"context"
	"net/http"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
)

// Info provides contextual stream metadata for element routing and destination file header configuration.
type Info struct {
	// Pipe provides metadata regarding the upstream Pipe.
	Pipe flowz.PipeInfo

	// Split provides metadata regarding the current input Split being consumed.
	Split flowz.SplitInfo

	// ElementIndex is the 0-based index of the element within the current input Split.
	ElementIndex int64
}

// Options configures the flowztkfszroute dynamic multi-file routing sink stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If empty, defaults to "route(" + in.GetName() + ")".
	Name string

	// Route maps each element to its destination file URL.
	// Called on the hot path for every element.
	// Returning nil (or a nil Url) cleanly skips writing for this element.
	Route func(ctx context.Context, info Info, elem T) (*urlz.Url, error)

	// Header optionally configures storage/HTTP headers for a destination URL.
	// It is called lazily ONCE when a new destination URL is first opened, passing
	// the Info of the element that triggered the file's creation.
	Header func(ctx context.Context, info Info, u *urlz.Url, outHeaders http.Header) error

	// Serializer optionally overrides format and compression serialization.
	// If nil:
	// - If T is flowziochunk.Chunk, flowztkfszreadchunk.Chunk, or []byte: chunks are written directly,
	//   wrapping any filename extension decorators (such as .gz).
	// - For all other types: resolved automatically via flowzio.ByExt[T](nil, path).
	Serializer *flowzio.Serializer[T]

	// MaxOpenFiles limits how many concurrent destination file upload streams can stay open simultaneously.
	// If <= 0, unconstrained. If the number of unique URLs exceeds this limit, an error is returned.
	MaxOpenFiles int

	// BatchSize specifies the buffer capacity of the element queue per destination file.
	// Defaults to 256 if <= 0.
	BatchSize int

	// OnError optionally handles errors encountered during routing, header resolution, serialization, upload, or stat.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
