package flowztkfszreadchunk

import (
	"context"
	"io"

	"github.com/infinity6-ai/gox/commonz/urlz"
)

// Chunk represents a streamable slice of bytes bounded by a source URL.
type Chunk struct {
	// Url is the source URL this chunk was read from.
	Url *urlz.Url
	// Data contains the raw bytes read from the stream.
	Data []byte
	// Index is the 0-based sequence index of this chunk within the Url.
	Index int
	// Offset is the absolute byte offset of this chunk within the Url.
	Offset int64
	// IsLast is true if this chunk represents the final bytes before EOF.
	IsLast bool
}

// Len returns the length of the chunk data.
func (c Chunk) Len() int {
	return len(c.Data)
}

// Options configures the flowztkfszreadchunk streaming pipeline stages.
type Options struct {
	// ChunkSize specifies the maximum size of each byte chunk.
	// Defaults to 64KB (65536 bytes) if <= 0.
	ChunkSize int

	// Reader optionally customizes how an io.ReadCloser is opened for a given Url.
	// If nil, defaults to fsz.Read(ctx, u).
	Reader func(ctx context.Context, u *urlz.Url) (io.ReadCloser, error)

	// OnError optionally handles errors encountered when opening or reading a Url.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances to the next Url.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
