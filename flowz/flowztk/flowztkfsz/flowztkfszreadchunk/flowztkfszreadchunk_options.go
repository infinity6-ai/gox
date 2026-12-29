package flowztkfszreadchunk

import (
	"context"
	"io"
	"net/http"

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

	// Reader optionally customizes how an io.ReadCloser and http.Header are opened for a given Url.
	// If nil, defaults to fsz.Read(ctx, u).
	Reader func(ctx context.Context, u *urlz.Url) (io.ReadCloser, http.Header, error)

	// OnLoad is called immediately after a URL is opened, before any chunks are read.
	//   - If the file was found, rc is non-nil and headers contains the storage/HTTP response headers.
	//   - If the file was not found, rc is nil (and headers may be empty or nil). In this case, OnError is NOT called.
	//
	// Handlers can:
	//   - Return (rc, nil) to proceed reading normally.
	//   - Return a decorated (wrappedRc, nil) to decompress, inspect, or transform the byte stream.
	//   - Return (nil, nil) to skip reading this URL (any active non-nil rc will be safely closed).
	//   - Return a fallback (fallbackRc, nil) when rc == nil to stream fallback content for missing files.
	//   - Return (nil, err) to signal an error for this URL.
	//
	// If OnLoad is nil and a file is not found, it is treated as an open error and routed to OnError.
	OnLoad func(ctx context.Context, u *urlz.Url, headers http.Header, rc io.ReadCloser) (io.ReadCloser, error)

	// OnError optionally handles errors encountered when opening or reading a Url.
	// If nil, any error immediately halts pipeline execution.
	// If OnError returns nil, the error is suppressed and the pipeline advances to the next Url.
	// If OnError returns a non-nil error, the pipeline halts with that error.
	OnError func(u *urlz.Url, err error) error
}
