package hashz

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"reflect"

	"github.com/infinity6-ai/gox/commonz/reflectz"
)

// Hasher64 represents any type that can compute its own deterministic 64-bit hash.
type Hasher64 interface {
	Hash64() uint64
}

// ErrNonDeterministic is returned when attempting to hash a value that cannot be hashed deterministically across processes.
var ErrNonDeterministic = errors.New("non-deterministic value encountered")

const (
	offset64 uint64 = 14695981039346656037
	prime64  uint64 = 1099511628211

	canonicalNaN uint64 = 0x7ff8000000000001

	tagNil          byte = 0x00
	tagBool         byte = 0x01
	tagInt          byte = 0x02
	tagUint         byte = 0x03
	tagFloat        byte = 0x04
	tagString       byte = 0x05
	tagBytes        byte = 0x06
	tagHasher64     byte = 0x07
	tagStructStart  byte = 0x10
	tagStructEnd    byte = 0x11
	tagFieldStart   byte = 0x12
	tagFieldEnd     byte = 0x13
	tagSliceStart   byte = 0x14
	tagSliceEnd     byte = 0x15
	tagMapStart     byte = 0x16
	tagMapEnd       byte = 0x17
	tagMapKey       byte = 0x18
	tagMapValue     byte = 0x19
	tagPointerStart byte = 0x1A
	tagPointerEnd   byte = 0x1B
)

// Mix64 applies the Murmur3 64-bit avalanche mixer to ensure 100% bit diffusion.
func Mix64(h uint64) uint64 {
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return h
}

// Compute returns a deterministic 64-bit cross-process hash of v.
// It uses zero-allocation fast paths for known primitive types and Hasher64,
// and delegates composite types (structs, maps, slices) to deterministic reflectz traversal.
func Compute[T any](v T) uint64 {
	h, err := ComputeE(v)
	if err != nil {
		panic(fmt.Errorf("hashz compute failed: %w", err))
	}
	return h
}

// ComputeE returns a deterministic 64-bit cross-process hash of v, or an error if traversal failed.
func ComputeE[T any](v T) (uint64, error) {
	if h, ok := any(v).(Hasher64); ok && !isNilInterfaceOrPtr(h) {
		h64 := offset64
		h64 = fnvAddByte(h64, tagHasher64)
		h64 = fnvAddUint64(h64, h.Hash64())
		return Mix64(h64), nil
	}

	switch val := any(v).(type) {
	case string:
		return fastHashString(val), nil
	case []byte:
		return fastHashBytes(val), nil
	case int:
		return fastHashInt64(int64(val)), nil
	case int64:
		return fastHashInt64(val), nil
	case int32:
		return fastHashInt64(int64(val)), nil
	case int16:
		return fastHashInt64(int64(val)), nil
	case int8:
		return fastHashInt64(int64(val)), nil
	case uint:
		return fastHashUint64(uint64(val)), nil
	case uint64:
		return fastHashUint64(val), nil
	case uint32:
		return fastHashUint64(uint64(val)), nil
	case uint16:
		return fastHashUint64(uint64(val)), nil
	case uint8:
		return fastHashUint64(uint64(val)), nil
	case uintptr:
		return fastHashUint64(uint64(val)), nil
	case bool:
		return fastHashBool(val), nil
	case float64:
		return fastHashFloat64(val), nil
	case float32:
		return fastHashFloat32(val), nil
	case nil:
		h := offset64
		h = fnvAddByte(h, tagNil)
		return Mix64(h), nil
	}

	return walkAndHash(v)
}

// Bucket maps a 64-bit hash to a bucket index in [0, numBuckets) using Lemire fast-range reduction.
func Bucket(hash uint64, numBuckets int) int {
	if numBuckets <= 0 {
		panic(fmt.Errorf("numBuckets must be greater than 0, got %d", numBuckets))
	}
	hi, _ := bits.Mul64(hash, uint64(numBuckets))
	return int(hi)
}

// Compare compares two values by their deterministic 64-bit hash.
func Compare[T any](a, b T) int {
	ha := Compute(a)
	hb := Compute(b)
	if ha < hb {
		return -1
	}
	if ha > hb {
		return 1
	}
	return 0
}

func fastHashString(s string) uint64 {
	h := offset64
	h = fnvAddByte(h, tagString)
	h = fnvAddUint64(h, uint64(len(s)))
	h = fnvAddString(h, s)
	return Mix64(h)
}

func fastHashBytes(b []byte) uint64 {
	h := offset64
	h = fnvAddByte(h, tagBytes)
	h = fnvAddUint64(h, uint64(len(b)))
	h = fnvAddBytes(h, b)
	return Mix64(h)
}

func fastHashInt64(v int64) uint64 {
	h := offset64
	h = fnvAddByte(h, tagInt)
	h = fnvAddUint64(h, uint64(v))
	return Mix64(h)
}

func fastHashUint64(v uint64) uint64 {
	h := offset64
	h = fnvAddByte(h, tagUint)
	h = fnvAddUint64(h, v)
	return Mix64(h)
}

func fastHashBool(v bool) uint64 {
	h := offset64
	h = fnvAddByte(h, tagBool)
	if v {
		h = fnvAddByte(h, 1)
	} else {
		h = fnvAddByte(h, 0)
	}
	return Mix64(h)
}

func fastHashFloat64(f float64) uint64 {
	if f == 0 {
		f = 0.0
	}
	var bits uint64
	if math.IsNaN(f) {
		bits = canonicalNaN
	} else {
		bits = math.Float64bits(f)
	}
	h := offset64
	h = fnvAddByte(h, tagFloat)
	h = fnvAddUint64(h, bits)
	return Mix64(h)
}

func fastHashFloat32(f float32) uint64 {
	return fastHashFloat64(float64(f))
}

func walkAndHash(v any) (uint64, error) {
	h := offset64
	err := reflectz.Walk(v, func(entry reflectz.Entry) error {
		if !entry.Deterministic {
			return fmt.Errorf("cannot hash non-deterministic value of kind %s at path %q: %w", entry.Value.Kind(), entry.Path(), ErrNonDeterministic)
		}

		// Check Hasher64 on composite / pointer entries
		if entry.Kind == reflectz.KindStructStart || entry.Kind == reflectz.KindPointerStart {
			if entry.Value.IsValid() && entry.Value.CanInterface() {
				if h64, ok := entry.Value.Interface().(Hasher64); ok && !isNilInterfaceOrPtr(h64) {
					h = fnvAddByte(h, tagHasher64)
					h = fnvAddUint64(h, h64.Hash64())
					return reflectz.SkipChildren
				}
			}
		}

		switch entry.Kind {
		case reflectz.KindNil:
			h = fnvAddByte(h, tagNil)
		case reflectz.KindStructStart:
			h = fnvAddByte(h, tagStructStart)
		case reflectz.KindStructEnd:
			h = fnvAddByte(h, tagStructEnd)
		case reflectz.KindFieldStart:
			h = fnvAddByte(h, tagFieldStart)
			h = fnvAddString(h, entry.FieldName)
		case reflectz.KindFieldEnd:
			h = fnvAddByte(h, tagFieldEnd)
		case reflectz.KindSliceStart:
			if entry.Value.Type().Elem().Kind() == reflect.Uint8 {
				h = fnvAddByte(h, tagBytes)
				bytes := entry.Value.Bytes()
				h = fnvAddUint64(h, uint64(len(bytes)))
				h = fnvAddBytes(h, bytes)
				return reflectz.SkipChildren
			}
			h = fnvAddByte(h, tagSliceStart)
			h = fnvAddUint64(h, uint64(entry.Index))
		case reflectz.KindSliceEnd:
			h = fnvAddByte(h, tagSliceEnd)
		case reflectz.KindArrayStart:
			h = fnvAddByte(h, tagSliceStart)
			h = fnvAddUint64(h, uint64(entry.Index))
		case reflectz.KindArrayEnd:
			h = fnvAddByte(h, tagSliceEnd)
		case reflectz.KindMapStart:
			h = fnvAddByte(h, tagMapStart)
			h = fnvAddUint64(h, uint64(entry.Index))
		case reflectz.KindMapEnd:
			h = fnvAddByte(h, tagMapEnd)
		case reflectz.KindMapKey:
			h = fnvAddByte(h, tagMapKey)
		case reflectz.KindMapValue:
			h = fnvAddByte(h, tagMapValue)
		case reflectz.KindPointerStart:
			h = fnvAddByte(h, tagPointerStart)
		case reflectz.KindPointerEnd:
			h = fnvAddByte(h, tagPointerEnd)
		case reflectz.KindLeaf:
			hashLeaf(&h, entry.Value)
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("walk and hash failed: %w", err)
	}
	return Mix64(h), nil
}

func hashLeaf(h *uint64, v reflect.Value) {
	switch v.Kind() {
	case reflect.Bool:
		*h = fnvAddByte(*h, tagBool)
		if v.Bool() {
			*h = fnvAddByte(*h, 1)
		} else {
			*h = fnvAddByte(*h, 0)
		}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		*h = fnvAddByte(*h, tagInt)
		*h = fnvAddUint64(*h, uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		*h = fnvAddByte(*h, tagUint)
		*h = fnvAddUint64(*h, v.Uint())
	case reflect.Float32, reflect.Float64:
		*h = fnvAddByte(*h, tagFloat)
		f := v.Float()
		if f == 0 {
			f = 0.0
		}
		var bits uint64
		if math.IsNaN(f) {
			bits = canonicalNaN
		} else {
			bits = math.Float64bits(f)
		}
		*h = fnvAddUint64(*h, bits)
	case reflect.String:
		*h = fnvAddByte(*h, tagString)
		s := v.String()
		*h = fnvAddUint64(*h, uint64(len(s)))
		*h = fnvAddString(*h, s)
	default:
		*h = fnvAddByte(*h, tagString)
		s := fmt.Sprint(v.Interface())
		*h = fnvAddUint64(*h, uint64(len(s)))
		*h = fnvAddString(*h, s)
	}
}

func fnvAddByte(h uint64, b byte) uint64 {
	h ^= uint64(b)
	h *= prime64
	return h
}

func fnvAddBytes(h uint64, b []byte) uint64 {
	for _, c := range b {
		h ^= uint64(c)
		h *= prime64
	}
	return h
}

func fnvAddString(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime64
	}
	return h
}

func fnvAddUint64(h uint64, v uint64) uint64 {
	h ^= (v >> 56) & 0xff
	h *= prime64
	h ^= (v >> 48) & 0xff
	h *= prime64
	h ^= (v >> 40) & 0xff
	h *= prime64
	h ^= (v >> 32) & 0xff
	h *= prime64
	h ^= (v >> 24) & 0xff
	h *= prime64
	h ^= (v >> 16) & 0xff
	h *= prime64
	h ^= (v >> 8) & 0xff
	h *= prime64
	h ^= v & 0xff
	h *= prime64
	return h
}

func isNilInterfaceOrPtr(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	default:
		return false
	}
}
