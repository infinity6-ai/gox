package flowziochunk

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
