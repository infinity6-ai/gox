package element

import (
	"unsafe"
)

// Sizer exposes memory footprint for byte-budgeted dynamic buffers.
type Sizer interface {
	ByteSize() int // -1 if unknown / dynamic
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
