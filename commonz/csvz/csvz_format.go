package csvz

import (
	"encoding"
	"encoding/csv"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/infinity6-ai/gox/commonz/constraintz/blobz"
)

// FormatStream writes CSV rows to w one by one as they are produced by fn.
// It maintains O(1) memory usage regardless of dataset size by streaming directly.
func FormatStream[T any](w io.Writer, opts Options, fn func() (T, bool, error)) error {
	opts.fix()

	csvW := csv.NewWriter(w)
	csvW.Comma = opts.Comma
	csvW.UseCRLF = opts.UseCRLF
	defer csvW.Flush()

	var zero T
	typ := reflect.TypeOf(zero)
	isPtr := typ.Kind() == reflect.Ptr
	elemTyp := typ
	if isPtr {
		elemTyp = typ.Elem()
	}
	isMap := elemTyp.Kind() == reflect.Map

	var structFields map[string]int
	if elemTyp.Kind() == reflect.Struct {
		structFields = make(map[string]int)
		for j := 0; j < elemTyp.NumField(); j++ {
			field := elemTyp.Field(j)
			if !field.IsExported() {
				continue
			}

			name := field.Tag.Get("csv")
			if name == "" {
				name = field.Tag.Get("json")
			}
			if name == "" {
				name = field.Name
			}

			if name == "-" {
				continue
			}
			if idx := strings.Index(name, ","); idx != -1 {
				name = name[:idx]
			}

			structFields[strings.ToLower(name)] = j
		}
	}

	var headers []string
	var firstItem T
	var hasFirstItem bool

	if len(opts.Headers) > 0 {
		headers = opts.Headers
	} else {
		// Check RecordHeaderProvider
		sample := reflect.New(elemTyp)
		if hp, ok := sample.Interface().(RecordHeaderProvider); ok {
			headers = hp.CSVHeaders()
		} else if hp, ok := sample.Elem().Interface().(RecordHeaderProvider); ok {
			headers = hp.CSVHeaders()
		} else if elemTyp.Kind() == reflect.Struct {
			for i := 0; i < elemTyp.NumField(); i++ {
				field := elemTyp.Field(i)
				if !field.IsExported() {
					continue
				}

				name := field.Tag.Get("csv")
				if name == "" {
					name = field.Tag.Get("json")
				}
				if name == "" {
					name = field.Name
				}

				if name == "-" {
					continue
				}
				if idx := strings.Index(name, ","); idx != -1 {
					name = name[:idx]
				}

				headers = append(headers, name)
			}
		} else if isMap {
			// Read the first item from the generator to discover map keys as headers
			item, keepGoing, err := fn()
			if err != nil {
				return err
			}
			if !keepGoing {
				return nil // empty map stream
			}
			firstItem = item
			hasFirstItem = true

			val := reflect.ValueOf(firstItem)
			if isPtr {
				val = val.Elem()
			}
			for _, key := range val.MapKeys() {
				headers = append(headers, key.String())
			}
		} else {
			return fmt.Errorf("unsupported type %v: must be a struct, map, or implement RecordHeaderProvider", elemTyp)
		}
	}

	// Precompile field mapping from header index to struct field index
	var headerToField []int
	if structFields != nil {
		headerToField = make([]int, len(headers))
		for hIdx, h := range headers {
			if fIdx, ok := structFields[strings.ToLower(h)]; ok {
				headerToField[hIdx] = fIdx
			} else {
				headerToField[hIdx] = -1
			}
		}
	}

	if err := csvW.Write(headers); err != nil {
		return fmt.Errorf("failed to write headers: %w", err)
	}

	writeItem := func(rowIdx int, item T) error {
		val := reflect.ValueOf(item)
		if isPtr {
			if val.IsNil() {
				return nil
			}
			val = val.Elem()
		}

		var row []string
		var marshaled bool

		if val.CanAddr() {
			if m, ok := val.Addr().Interface().(RecordMarshaler); ok {
				r, err := m.MarshalCSVRecord()
				if err != nil {
					return fmt.Errorf("failed to marshal record at row %d: %w", rowIdx, err)
				}
				row = r
				marshaled = true
			}
		} else {
			ptr := reflect.New(val.Type())
			ptr.Elem().Set(val)
			if m, ok := ptr.Interface().(RecordMarshaler); ok {
				r, err := m.MarshalCSVRecord()
				if err != nil {
					return fmt.Errorf("failed to marshal record at row %d: %w", rowIdx, err)
				}
				row = r
				marshaled = true
			}
		}

		if !marshaled {
			if m, ok := val.Interface().(RecordMarshaler); ok {
				r, err := m.MarshalCSVRecord()
				if err != nil {
					return fmt.Errorf("failed to marshal record at row %d: %w", rowIdx, err)
				}
				row = r
				marshaled = true
			}
		}

		if !marshaled {
			row = make([]string, len(headers))
			if isMap {
				for j, header := range headers {
					mapVal := val.MapIndex(reflect.ValueOf(header))
					if mapVal.IsValid() {
						str, err := getStringValue(mapVal)
						if err != nil {
							return fmt.Errorf("row %d column %q: %w", rowIdx, header, err)
						}
						row[j] = str
					}
				}
			} else {
				for hIdx, fIdx := range headerToField {
					if fIdx < 0 {
						continue
					}
					str, err := getStringValue(val.Field(fIdx))
					if err != nil {
						return fmt.Errorf("row %d column %q: %w", rowIdx, headers[hIdx], err)
					}
					row[hIdx] = str
				}
			}
		}

		if err := csvW.Write(row); err != nil {
			return fmt.Errorf("failed to write row %d: %w", rowIdx, err)
		}
		return nil
	}

	lineIdx := 1
	if hasFirstItem {
		if err := writeItem(lineIdx, firstItem); err != nil {
			return err
		}
		lineIdx++
	}

	for {
		item, keepGoing, err := fn()
		if err != nil {
			return err
		}
		if !keepGoing {
			break
		}

		if err := writeItem(lineIdx, item); err != nil {
			return err
		}
		lineIdx++
	}

	return nil
}

// FormatReadCloser returns an io.ReadCloser that provides the CSV-encoded representation
// of elements retrieved by calling fn. It streams the output via an io.Pipe and does
// not buffer the entire CSV in memory. The caller must close the reader when finished.
func FormatReadCloser[T any](opts Options, fn func() (T, bool, error)) io.ReadCloser {
	r, w := io.Pipe()

	go func() {
		var err error
		defer func() {
			w.CloseWithError(err)
		}()
		err = FormatStream(w, opts, fn)
	}()

	return r
}

// FormatReader streams the CSV-encoded representation of elements produced by fn to consumer.
// It automatically closes the underlying stream once consumer completes.
func FormatReader[T any](opts Options, fn func() (T, bool, error), consumer func(r io.Reader) error) error {
	r := FormatReadCloser(opts, fn)
	defer r.Close()
	return consumer(r)
}

// FormatWriter marshals the slice v into CSV and writes it to w.
func FormatWriter[T any](w io.Writer, v []T, opts Options) error {
	if len(v) == 0 {
		return nil
	}
	i := 0
	return FormatStream(w, opts, func() (T, bool, error) {
		if i >= len(v) {
			var zero T
			return zero, false, nil
		}
		item := v[i]
		i++
		return item, true, nil
	})
}

// Format marshals the slice v into CSV and returns it as a blobz.Blob.
func Format[T any](v []T, opts Options) (blobz.Blob, error) {
	var buf strings.Builder
	if err := FormatWriter(&buf, v, opts); err != nil {
		return nil, err
	}
	return blobz.New(buf.String()), nil
}

func getStringValue(v reflect.Value) (string, error) {
	if !v.IsValid() {
		return "", nil
	}

	// Dereference pointers
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return "", nil
		}
		return getStringValue(v.Elem())
	}

	// Interface unpacking
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return "", nil
		}
		return getStringValue(v.Elem())
	}

	// Custom formatters
	if v.CanAddr() {
		if m, ok := v.Addr().Interface().(FieldMarshaler); ok {
			return m.MarshalCSV()
		}
		if m, ok := v.Addr().Interface().(encoding.TextMarshaler); ok {
			b, err := m.MarshalText()
			return string(b), err
		}
	} else if v.CanInterface() {
		if m, ok := v.Interface().(FieldMarshaler); ok {
			return m.MarshalCSV()
		}
		if m, ok := v.Interface().(encoding.TextMarshaler); ok {
			b, err := m.MarshalText()
			return string(b), err
		}
	}

	switch v.Kind() {
	case reflect.String:
		return v.String(), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%d", v.Int()), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fmt.Sprintf("%d", v.Uint()), nil
	case reflect.Float32, reflect.Float64:
		return fmt.Sprintf("%g", v.Float()), nil
	case reflect.Bool:
		if v.Bool() {
			return "true", nil
		}
		return "false", nil
	default:
		return "", fmt.Errorf("unsupported type: %v", v.Type())
	}
}
