package reflectz

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
)

// SkipChildren is an error sentinel that a WalkFunc can return to instruct Walk
// to skip descending into the children of the current node (e.g. struct fields, pointer targets).
var SkipChildren = errors.New("skip children")

// ErrCycleDetected is returned when a pointer cycle is detected during traversal.
var ErrCycleDetected = errors.New("pointer cycle detected")

// ErrMaxDepthExceeded is returned when the traversal exceeds the maximum configured depth.
var ErrMaxDepthExceeded = errors.New("maximum depth exceeded")

// EntryKind specifies the structural role of the node being visited.
type EntryKind int

const (
	KindInvalid EntryKind = iota
	KindNil
	KindLeaf
	KindStructStart
	KindStructEnd
	KindFieldStart
	KindFieldEnd
	KindSliceStart
	KindSliceEnd
	KindArrayStart
	KindArrayEnd
	KindMapStart
	KindMapEnd
	KindMapKey
	KindMapValue
	KindPointerStart
	KindPointerEnd
)

func (k EntryKind) String() string {
	switch k {
	case KindNil:
		return "Nil"
	case KindLeaf:
		return "Leaf"
	case KindStructStart:
		return "StructStart"
	case KindStructEnd:
		return "StructEnd"
	case KindFieldStart:
		return "FieldStart"
	case KindFieldEnd:
		return "FieldEnd"
	case KindSliceStart:
		return "SliceStart"
	case KindSliceEnd:
		return "SliceEnd"
	case KindArrayStart:
		return "ArrayStart"
	case KindArrayEnd:
		return "ArrayEnd"
	case KindMapStart:
		return "MapStart"
	case KindMapEnd:
		return "MapEnd"
	case KindMapKey:
		return "MapKey"
	case KindMapValue:
		return "MapValue"
	case KindPointerStart:
		return "PointerStart"
	case KindPointerEnd:
		return "PointerEnd"
	default:
		return "Invalid"
	}
}

// Entry describes the current structural node being visited during traversal.
type Entry struct {
	Kind          EntryKind
	Value         reflect.Value
	FieldName     string // Exported struct field name (KindFieldStart / KindFieldEnd)
	Index         int    // Field index in struct, element index in slice/array/map, or collection length
	Depth         int    // Current recursion depth
	Deterministic bool   // True if the value is deterministic and stable across processes
	Parent        *Entry // Immediate enclosing structural parent (nil at root)
}

// Path returns a dot- and bracket-formatted path representing the location of the entry.
// For example: "User.Addresses[0].City".
func (e *Entry) Path() string {
	if e == nil {
		return ""
	}
	var segments []string
	for cur := e; cur != nil; cur = cur.Parent {
		if cur.FieldName != "" && (cur.Kind == KindFieldStart || cur.Kind == KindFieldEnd) {
			segments = append(segments, cur.FieldName)
		} else if cur.Parent != nil && (cur.Parent.Kind == KindSliceStart || cur.Parent.Kind == KindArrayStart) {
			segments = append(segments, fmt.Sprintf("[%d]", cur.Index))
		} else if cur.Kind == KindMapKey {
			segments = append(segments, fmt.Sprintf("[key:%d]", cur.Index))
		} else if cur.Kind == KindMapValue {
			segments = append(segments, fmt.Sprintf("[val:%d]", cur.Index))
		}
	}
	slices.Reverse(segments)

	var b strings.Builder
	for i, seg := range segments {
		if strings.HasPrefix(seg, "[") || i == 0 {
			b.WriteString(seg)
		} else {
			b.WriteString(".")
			b.WriteString(seg)
		}
	}
	return b.String()
}

// WalkFunc is the callback invoked for each structural node during traversal.
type WalkFunc func(entry Entry) error

// WalkOptions configures deterministic traversal.
type WalkOptions struct {
	MaxDepth int
}

// DefaultWalkOptions provides sane defaults for deterministic traversal.
var DefaultWalkOptions = WalkOptions{
	MaxDepth: 128,
}

// Walk deterministically traverses value v using DefaultWalkOptions.
// Non-public (unexported) struct fields are automatically skipped.
// Map keys are deterministically sorted before traversal.
func Walk(v any, fn WalkFunc) error {
	return WalkWithOptions(v, DefaultWalkOptions, fn)
}

// WalkValue deterministically traverses reflect.Value v using DefaultWalkOptions.
func WalkValue(v reflect.Value, fn WalkFunc) error {
	return walkWithOptions(v, DefaultWalkOptions, fn)
}

// WalkWithOptions deterministically traverses value v using custom options.
func WalkWithOptions(v any, opts WalkOptions, fn WalkFunc) error {
	return walkWithOptions(reflect.ValueOf(v), opts, fn)
}

type walker struct {
	opts    WalkOptions
	visited map[uintptr]bool
	fn      WalkFunc
}

func walkWithOptions(v reflect.Value, opts WalkOptions, fn WalkFunc) error {
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultWalkOptions.MaxDepth
	}
	w := &walker{
		opts:    opts,
		visited: make(map[uintptr]bool),
		fn:      fn,
	}
	if err := w.walk(v, nil, 0, 0); err != nil {
		return fmt.Errorf("reflectz walk failed: %w", err)
	}
	return nil
}

func isTypeDeterministic(t reflect.Type) bool {
	if t == nil {
		return true
	}
	switch t.Kind() {
	case reflect.Func, reflect.Chan, reflect.UnsafePointer, reflect.Pointer:
		return false
	case reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			sf := t.Field(i)
			if sf.IsExported() {
				if !isTypeDeterministic(sf.Type) {
					return false
				}
			}
		}
		return true
	case reflect.Array:
		return isTypeDeterministic(t.Elem())
	default:
		return true
	}
}

func isDeterministic(v reflect.Value, parent *Entry) bool {
	if parent != nil && !parent.Deterministic {
		return false
	}
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return false
	case reflect.Map:
		return isTypeDeterministic(v.Type().Key())
	default:
		return true
	}
}

func (w *walker) walk(v reflect.Value, parent *Entry, index int, depth int) error {
	if depth > w.opts.MaxDepth {
		return fmt.Errorf("depth %d exceeds max %d: %w", depth, w.opts.MaxDepth, ErrMaxDepthExceeded)
	}

	det := isDeterministic(v, parent)

	if !v.IsValid() {
		return w.fn(Entry{Kind: KindNil, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
	}

	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return w.fn(Entry{Kind: KindNil, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
		}
		ptr := v.Pointer()
		if w.visited[ptr] {
			return fmt.Errorf("pointer %x cycle at depth %d: %w", ptr, depth, ErrCycleDetected)
		}
		w.visited[ptr] = true
		defer func() {
			delete(w.visited, ptr)
		}()

		ptrEntry := Entry{Kind: KindPointerStart, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent}
		if err := w.fn(ptrEntry); err != nil {
			if errors.Is(err, SkipChildren) {
				return nil
			}
			return err
		}
		if err := w.walk(v.Elem(), &ptrEntry, index, depth+1); err != nil {
			return err
		}
		return w.fn(Entry{Kind: KindPointerEnd, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	case reflect.Interface:
		if v.IsNil() {
			return w.fn(Entry{Kind: KindNil, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
		}
		return w.walk(v.Elem(), parent, index, depth)

	case reflect.Struct:
		structEntry := Entry{Kind: KindStructStart, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent}
		if err := w.fn(structEntry); err != nil {
			if errors.Is(err, SkipChildren) {
				return nil
			}
			return err
		}

		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			fieldVal := v.Field(i)
			fieldDet := structEntry.Deterministic && isDeterministic(fieldVal, &structEntry)
			fieldStart := Entry{
				Kind:          KindFieldStart,
				Value:         fieldVal,
				FieldName:     sf.Name,
				Index:         i,
				Depth:         depth + 1,
				Deterministic: fieldDet,
				Parent:        &structEntry,
			}
			if err := w.fn(fieldStart); err != nil {
				if errors.Is(err, SkipChildren) {
					continue
				}
				return err
			}
			if err := w.walk(fieldVal, &fieldStart, i, depth+1); err != nil {
				return err
			}
			if err := w.fn(Entry{
				Kind:          KindFieldEnd,
				Value:         fieldVal,
				FieldName:     sf.Name,
				Index:         i,
				Depth:         depth + 1,
				Deterministic: fieldDet,
				Parent:        &structEntry,
			}); err != nil {
				return err
			}
		}
		return w.fn(Entry{Kind: KindStructEnd, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	case reflect.Slice:
		if v.IsNil() {
			return w.fn(Entry{Kind: KindNil, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
		}
		length := v.Len()
		sliceEntry := Entry{Kind: KindSliceStart, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent}
		if err := w.fn(sliceEntry); err != nil {
			if errors.Is(err, SkipChildren) {
				return nil
			}
			return err
		}
		for i := 0; i < length; i++ {
			if err := w.walk(v.Index(i), &sliceEntry, i, depth+1); err != nil {
				return err
			}
		}
		return w.fn(Entry{Kind: KindSliceEnd, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	case reflect.Array:
		length := v.Len()
		arrayEntry := Entry{Kind: KindArrayStart, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent}
		if err := w.fn(arrayEntry); err != nil {
			if errors.Is(err, SkipChildren) {
				return nil
			}
			return err
		}
		for i := 0; i < length; i++ {
			if err := w.walk(v.Index(i), &arrayEntry, i, depth+1); err != nil {
				return err
			}
		}
		return w.fn(Entry{Kind: KindArrayEnd, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	case reflect.Map:
		if v.IsNil() {
			return w.fn(Entry{Kind: KindNil, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
		}
		mapEntry := Entry{Kind: KindMapStart, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent}
		if err := w.fn(mapEntry); err != nil {
			if errors.Is(err, SkipChildren) {
				return nil
			}
			return err
		}

		keys := v.MapKeys()
		SortValues(keys)

		for i, k := range keys {
			val := v.MapIndex(k)
			keyEntry := Entry{
				Kind:          KindMapKey,
				Value:         k,
				Index:         i,
				Depth:         depth + 1,
				Deterministic: mapEntry.Deterministic && isDeterministic(k, &mapEntry),
				Parent:        &mapEntry,
			}
			if err := w.fn(keyEntry); err != nil {
				if errors.Is(err, SkipChildren) {
					continue
				}
				return err
			}
			if err := w.walk(k, &keyEntry, i, depth+1); err != nil {
				return err
			}
			valEntry := Entry{
				Kind:          KindMapValue,
				Value:         val,
				Index:         i,
				Depth:         depth + 1,
				Deterministic: mapEntry.Deterministic && isDeterministic(val, &mapEntry),
				Parent:        &mapEntry,
			}
			if err := w.fn(valEntry); err != nil {
				if errors.Is(err, SkipChildren) {
					continue
				}
				return err
			}
			if err := w.walk(val, &valEntry, i, depth+1); err != nil {
				return err
			}
		}
		return w.fn(Entry{Kind: KindMapEnd, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	case reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128, reflect.String:
		return w.fn(Entry{Kind: KindLeaf, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})

	default:
		// Unsupported terminal kinds (chan, func, unsafePointer) are visited with det = false
		return w.fn(Entry{Kind: KindLeaf, Value: v, Index: index, Depth: depth, Deterministic: det, Parent: parent})
	}
}

// SortValues sorts a slice of reflect.Values deterministically in-place.
func SortValues(values []reflect.Value) {
	slices.SortFunc(values, CompareValues)
}

// CompareValues deterministically compares two reflect.Values.
// It returns -1 if a < b, 0 if a == b, and 1 if a > b.
func CompareValues(a, b reflect.Value) int {
	if !a.IsValid() && !b.IsValid() {
		return 0
	}
	if !a.IsValid() {
		return -1
	}
	if !b.IsValid() {
		return 1
	}
	if a.Kind() != b.Kind() {
		return cmp.Compare(int(a.Kind()), int(b.Kind()))
	}

	switch a.Kind() {
	case reflect.Bool:
		if a.Bool() == b.Bool() {
			return 0
		}
		if !a.Bool() && b.Bool() {
			return -1
		}
		return 1

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cmp.Compare(a.Int(), b.Int())

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return cmp.Compare(a.Uint(), b.Uint())

	case reflect.Float32, reflect.Float64:
		fa, fb := a.Float(), b.Float()
		if math.IsNaN(fa) && math.IsNaN(fb) {
			return 0
		}
		if math.IsNaN(fa) {
			return -1
		}
		if math.IsNaN(fb) {
			return 1
		}
		if fa == 0 && fb == 0 {
			return 0
		}
		return cmp.Compare(fa, fb)

	case reflect.String:
		return cmp.Compare(a.String(), b.String())

	case reflect.Pointer, reflect.UnsafePointer:
		return cmp.Compare(a.Pointer(), b.Pointer())

	case reflect.Struct:
		t := a.Type()
		for i := 0; i < a.NumField(); i++ {
			sf := t.Field(i)
			if !sf.IsExported() {
				continue
			}
			if c := CompareValues(a.Field(i), b.Field(i)); c != 0 {
				return c
			}
		}
		return 0

	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			if c := CompareValues(a.Index(i), b.Index(i)); c != 0 {
				return c
			}
		}
		return 0

	default:
		if a.CanInterface() && b.CanInterface() {
			return cmp.Compare(fmt.Sprint(a.Interface()), fmt.Sprint(b.Interface()))
		}
		return 0
	}
}
