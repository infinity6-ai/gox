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

// Format marshals the slice v into CSV and returns it as a blobz.Blob.
func Format[T any](v []T, opts Options) (blobz.Blob, error) {
	var buf strings.Builder
	if err := FormatWriter(&buf, v, opts); err != nil {
		return nil, err
	}
	return blobz.New(buf.String()), nil
}

// FormatWriter marshals the slice v into CSV and writes it to w.
func FormatWriter[T any](w io.Writer, v []T, opts Options) error {
	opts.fix()

	csvW := csv.NewWriter(w)
	csvW.Comma = opts.Comma
	csvW.UseCRLF = opts.UseCRLF
	defer csvW.Flush()

	if len(v) == 0 {
		return nil
	}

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

	// Determine headers
	if len(opts.Headers) > 0 {
		headers = opts.Headers
	} else {
		// Check if type implements RecordHeaderProvider
		sample := reflect.New(elemTyp)
		if hp, ok := sample.Interface().(RecordHeaderProvider); ok {
			headers = hp.CSVHeaders()
		} else if hp, ok := sample.Elem().Interface().(RecordHeaderProvider); ok {
			headers = hp.CSVHeaders()
		} else if isMap {
			first := reflect.ValueOf(v[0])
			if isPtr {
				first = first.Elem()
			}
			for _, key := range first.MapKeys() {
				headers = append(headers, key.String())
			}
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
		} else {
			return fmt.Errorf("unsupported type %v: must be a struct, map, or implement RecordHeaderProvider", elemTyp)
		}
	}

	if err := csvW.Write(headers); err != nil {
		return fmt.Errorf("failed to write headers: %w", err)
	}

	// Write rows
	for i, item := range v {
		val := reflect.ValueOf(item)
		if isPtr {
			if val.IsNil() {
				continue
			}
			val = val.Elem()
		}

		var row []string
		var marshaled bool

		if val.CanAddr() {
			if m, ok := val.Addr().Interface().(RecordMarshaler); ok {
				r, err := m.MarshalCSVRecord()
				if err != nil {
					return fmt.Errorf("failed to marshal record at row %d: %w", i+1, err)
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
					return fmt.Errorf("failed to marshal record at row %d: %w", i+1, err)
				}
				row = r
				marshaled = true
			}
		}

		if !marshaled {
			if m, ok := val.Interface().(RecordMarshaler); ok {
				r, err := m.MarshalCSVRecord()
				if err != nil {
					return fmt.Errorf("failed to marshal record at row %d: %w", i+1, err)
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
							return fmt.Errorf("row %d column %q: %w", i+1, header, err)
						}
						row[j] = str
					}
				}
			} else {
				for hIdx, header := range headers {
					fieldIdx, ok := structFields[strings.ToLower(header)]
					if !ok {
						continue
					}
					str, err := getStringValue(val.Field(fieldIdx))
					if err != nil {
						return fmt.Errorf("row %d column %q: %w", i+1, header, err)
					}
					row[hIdx] = str
				}
			}
		}

		if err := csvW.Write(row); err != nil {
			return fmt.Errorf("failed to write row %d: %w", i+1, err)
		}
	}

	return nil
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
