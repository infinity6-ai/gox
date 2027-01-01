package element

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"unsafe"
)

// Sizer exposes memory footprint for byte-budgeted dynamic buffers.
type Sizer interface {
	ByteSize() int // -1 if unknown / dynamic
}

// Codec serializes and deserializes arbitrary types T for cluster and IPC transport.
type Codec[T any] interface {
	Encode(val T, dst []byte) ([]byte, error)
	Decode(data []byte) (T, error)
	Size(val T) int // -1 if unknown
}

// BytesCodec provides a zero-copy fast-path codec for []byte.
type BytesCodec struct{}

// Encode appends val to dst.
func (BytesCodec) Encode(val []byte, dst []byte) ([]byte, error) {
	return append(dst, val...), nil
}

// Decode returns the byte slice.
func (BytesCodec) Decode(data []byte) ([]byte, error) {
	return data, nil
}

// Size returns len(val).
func (BytesCodec) Size(val []byte) int {
	return len(val)
}

// StringCodec provides a fast-path codec for string.
type StringCodec struct{}

// Encode appends val bytes to dst.
func (StringCodec) Encode(val string, dst []byte) ([]byte, error) {
	return append(dst, val...), nil
}

// Decode converts bytes to string.
func (StringCodec) Decode(data []byte) (string, error) {
	return string(data), nil
}

// Size returns len(val).
func (StringCodec) Size(val string) int {
	return len(val)
}

type gobCodec[T any] struct{}

func (gobCodec[T]) Encode(val T, dst []byte) ([]byte, error) {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(val); err != nil {
		return nil, fmt.Errorf("gob encode failed: %w", err)
	}
	return append(dst, buf.Bytes()...), nil
}

func (gobCodec[T]) Decode(data []byte) (T, error) {
	var val T
	dec := gob.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&val); err != nil {
		return val, fmt.Errorf("gob decode failed: %w", err)
	}
	return val, nil
}

func (gobCodec[T]) Size(val T) int {
	return -1
}

// GobCodec returns a gob-based codec for type T.
func GobCodec[T any]() Codec[T] {
	return gobCodec[T]{}
}

// DefaultCodec resolves the default codec for type T (BytesCodec, StringCodec, or GobCodec).
func DefaultCodec[T any]() Codec[T] {
	var zero T
	switch (any)(zero).(type) {
	case []byte:
		return (any)(BytesCodec{}).(Codec[T])
	case string:
		return (any)(StringCodec{}).(Codec[T])
	default:
		return GobCodec[T]()
	}
}

// SizeOf estimates the byte footprint of val.
func SizeOf[T any](val T) int {
	if s, ok := (any)(val).(Sizer); ok {
		if sz := s.ByteSize(); sz >= 0 {
			return sz
		}
	}
	switch v := (any)(val).(type) {
	case []byte:
		return len(v)
	case string:
		return len(v)
	default:
		sz := int(unsafe.Sizeof(val))
		if sz <= 0 {
			return 1
		}
		return sz
	}
}
