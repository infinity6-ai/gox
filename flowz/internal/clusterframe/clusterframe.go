// Package clusterframe provides HTTP/2 wire framing for length-delimited streaming buffers.
package clusterframe

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// WriteFrame writes a 4-byte big-endian length prefix followed by data to w.
func WriteFrame(w io.Writer, data []byte) error {
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(data)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return fmt.Errorf("cluster write frame length: %w", err)
	}
	if len(data) > 0 {
		if _, err := w.Write(data); err != nil {
			return fmt.Errorf("cluster write frame payload: %w", err)
		}
	}
	return nil
}

// ReadFrame reads a 4-byte big-endian length prefix and returns the payload bytes.
// Returns io.EOF cleanly if stream terminates at frame boundary.
func ReadFrame(r io.Reader) ([]byte, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("cluster read frame length: %w", err)
	}
	length := binary.BigEndian.Uint32(lenBuf[:])
	if length == 0 {
		return []byte{}, nil
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, fmt.Errorf("cluster read frame payload: %w", err)
	}
	return buf, nil
}
