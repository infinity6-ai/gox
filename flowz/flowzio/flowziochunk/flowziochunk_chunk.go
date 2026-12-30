package flowziochunk

import (
	"fmt"

	"github.com/infinity6-ai/gox/commonz/errorz/must"
)

// ChunkData represents any type that can provide raw chunk bytes.
type ChunkData interface {
	ChunkData() []byte
}

// Chunk represents a streamable slice of raw bytes.
type Chunk struct {
	// Data contains the raw bytes read from the stream.
	Data []byte
	// Index is the 0-based sequence index of this chunk within the logical stream.
	Index int
	// Offset is the absolute byte offset of this chunk within the logical stream.
	Offset int64
	// IsLast is true if this chunk represents the final bytes before EOF.
	IsLast bool
}

// Len returns the length of the chunk data in bytes.
func (c Chunk) Len() int {
	return len(c.Data)
}

// ChunkData returns the raw bytes of the chunk.
func (c Chunk) ChunkData() []byte {
	return c.Data
}

// GetData extracts raw bytes from v if it implements ChunkData or is []byte.
// Returns an error if v is nil or an unsupported type.
func GetData(v any) ([]byte, error) {
	switch c := v.(type) {
	case ChunkData:
		return c.ChunkData(), nil
	case []byte:
		return c, nil
	default:
		return nil, fmt.Errorf("unsupported chunk type %T: must implement ChunkData or be []byte", v)
	}
}

// MustGetData extracts raw bytes from v or panics if v is an unsupported type.
func MustGetData(v any) []byte {
	return must.Must(GetData(v))
}
