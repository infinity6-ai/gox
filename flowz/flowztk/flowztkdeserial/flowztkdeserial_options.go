package flowztkdeserial

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
)

// Chunk represents a streamable slice of bytes bounded by a source URL.
type Chunk = flowztkfszreadchunk.Chunk

// Options configures the flowztkdeserial streaming pipeline stage.
type Options[T any] struct {
	// Name specifies an optional human-readable stage identifier.
	// If empty, defaults to "deserial(" + in.GetName() + ")".
	Name string

	// Resolver optionally customizes format and decorator resolution per URL.
	// If nil, defaults to resolving via flowzio.ByExt[T](nil, u.Path).
	Resolver func(ctx context.Context, u *urlz.Url) (*flowzio.Deserializer[T], error)

	// BatchSize specifies the internal buffer capacity for decoded items. Defaults to 256 if <= 0.
	BatchSize int

	// OnError optionally handles errors encountered when resolving format or decoding a URL.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances to the next Url.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
