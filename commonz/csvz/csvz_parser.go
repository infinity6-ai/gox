package csvz

import (
	"encoding"
	"encoding/csv"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"

	"github.com/infinity6-ai/gox/commonz/constraintz/blobz"
)

// Parse streams rows from r one-by-one, unmarshaling each record into type T
// and passing it to the callback fn. If fn returns false or an error, streaming stops.
func Parse[T any](r io.Reader, opts Options, fn func(v T) (bool, error)) error {
	opts.fix()

	csvR := csv.NewReader(r)
	csvR.Comma = opts.Comma
	csvR.Comment = opts.Comment
	csvR.LazyQuotes = opts.LazyQuotes
	csvR.TrimLeadingSpace = opts.TrimLeadingSpace
	csvR.FieldsPerRecord = opts.FieldsPerRecord

	var headers []string

	if len(opts.Headers) > 0 {
		headers = opts.Headers
	} else {
		firstRecord, err := csvR.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("failed to read csv headers: %w", err)
		}
		headers = firstRecord
	}

	var zero T
	typ := reflect.TypeOf(zero)
	isPtr := typ.Kind() == reflect.Ptr
	elemTyp := typ
	if isPtr {
		elemTyp = typ.Elem()
	}

	isMap := elemTyp.Kind() == reflect.Map

	// Check if type implements RecordUnmarshaler
	sample := reflect.New(elemTyp)
	_, isRecordUnmarshaler := sample.Interface().(RecordUnmarshaler)
	if !isRecordUnmarshaler {
		_, isRecordUnmarshaler = sample.Elem().Interface().(RecordUnmarshaler)
	}

	// Precompile header-to-struct-field mapping once for the entire stream
	var headerToField []int
	if !isRecordUnmarshaler && !isMap && elemTyp.Kind() == reflect.Struct {
		fieldMap := make(map[string]int)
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

			fieldMap[strings.ToLower(name)] = j
		}

		headerToField = make([]int, len(headers))
		for colIdx, h := range headers {
			if fIdx, ok := fieldMap[strings.ToLower(h)]; ok {
				headerToField[colIdx] = fIdx
			} else {
				headerToField[colIdx] = -1
			}
		}
	}

	lineNum := 0
	for {
		record, err := csvR.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read csv line %d: %w", lineNum+1, err)
		}
		lineNum++

		item := reflect.New(elemTyp).Elem()

		if isRecordUnmarshaler {
			if u, ok := item.Addr().Interface().(RecordUnmarshaler); ok {
				if err := u.UnmarshalCSVRecord(headers, record); err != nil {
					return fmt.Errorf("failed to parse row %d: %w", lineNum, err)
				}
			} else if u, ok := item.Interface().(RecordUnmarshaler); ok {
				if err := u.UnmarshalCSVRecord(headers, record); err != nil {
					return fmt.Errorf("failed to parse row %d: %w", lineNum, err)
				}
			}
		} else if isMap {
			if item.IsNil() {
				item.Set(reflect.MakeMap(elemTyp))
			}
			if err := unmarshalMap(headers, record, item); err != nil {
				return fmt.Errorf("failed to parse row %d: %w", lineNum, err)
			}
		} else if elemTyp.Kind() == reflect.Struct {
			for colIdx, valStr := range record {
				if colIdx >= len(headerToField) {
					break
				}
				fIdx := headerToField[colIdx]
				if fIdx < 0 {
					continue
				}
				fieldVal := item.Field(fIdx)
				if err := setStringValue(fieldVal, valStr); err != nil {
					return fmt.Errorf("failed to parse row %d column %q: %w", lineNum, headers[colIdx], err)
				}
			}
		} else {
			return fmt.Errorf("unsupported type %v: must be a struct, map, or implement RecordUnmarshaler", elemTyp)
		}

		var out T
		if isPtr {
			ptr := reflect.New(elemTyp)
			ptr.Elem().Set(item)
			out = ptr.Interface().(T)
		} else {
			out = item.Interface().(T)
		}

		keepGoing, cbErr := fn(out)
		if cbErr != nil {
			return cbErr
		}
		if !keepGoing {
			break
		}
	}

	return nil
}

// ParseInto reads the CSV from r, appends all decoded elements into the slice pointed to by v,
// and returns the count of loaded records.
func ParseInto[T any](r io.Reader, v *[]T, opts Options) (int, error) {
	if v == nil {
		return 0, fmt.Errorf("destination slice pointer cannot be nil")
	}
	count := 0
	err := Parse[T](r, opts, func(item T) (bool, error) {
		*v = append(*v, item)
		count++
		return true, nil
	})
	if err != nil {
		return count, fmt.Errorf("failed to parse csv into slice: %w", err)
	}
	return count, nil
}

// ParseData streams rows from in-memory blobz.Data (string or []byte).
func ParseData[T any, I blobz.Data](data I, opts Options, fn func(v T) (bool, error)) error {
	return Parse[T](blobz.New(data).NewReader(), opts, fn)
}

// ParseDataInto parses rows from in-memory blobz.Data into a slice.
func ParseDataInto[T any, I blobz.Data](data I, v *[]T, opts Options) (int, error) {
	return ParseInto[T](blobz.New(data).NewReader(), v, opts)
}

func unmarshalMap(headers []string, row []string, mapVal reflect.Value) error {
	elemType := mapVal.Type().Elem()
	for i, valStr := range row {
		if i >= len(headers) {
			continue // extra columns are ignored
		}
		header := headers[i]

		keyVal := reflect.ValueOf(header)
		valVal := reflect.New(elemType).Elem()

		if err := setStringValue(valVal, valStr); err != nil {
			return fmt.Errorf("column %q: %w", header, err)
		}
		mapVal.SetMapIndex(keyVal, valVal)
	}
	return nil
}

func setStringValue(v reflect.Value, str string) error {
	if !v.CanSet() {
		return nil
	}

	// Fast path for string
	if v.Kind() == reflect.String {
		v.SetString(str)
		return nil
	}

	// Any interface{} (map[string]any case)
	if v.Kind() == reflect.Interface && v.NumMethod() == 0 {
		v.Set(reflect.ValueOf(str))
		return nil
	}

	// Check for FieldUnmarshaler (csvz custom)
	if v.CanAddr() {
		if u, ok := v.Addr().Interface().(FieldUnmarshaler); ok {
			return u.UnmarshalCSV(str)
		}
		if u, ok := v.Addr().Interface().(encoding.TextUnmarshaler); ok {
			return u.UnmarshalText([]byte(str))
		}
	}

	// Native types fallback
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if str == "" {
			return nil
		}
		n, err := strconv.ParseInt(str, 10, 64)
		if err != nil {
			return err
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if str == "" {
			return nil
		}
		n, err := strconv.ParseUint(str, 10, 64)
		if err != nil {
			return err
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		if str == "" {
			return nil
		}
		f, err := strconv.ParseFloat(str, 64)
		if err != nil {
			return err
		}
		v.SetFloat(f)
	case reflect.Bool:
		if str == "" {
			return nil
		}
		b, err := strconv.ParseBool(str)
		if err != nil {
			return err
		}
		v.SetBool(b)
	case reflect.Ptr:
		if str == "" {
			return nil // leave nil
		}
		elem := reflect.New(v.Type().Elem())
		if err := setStringValue(elem.Elem(), str); err != nil {
			return err
		}
		v.Set(elem)
	default:
		return fmt.Errorf("unsupported field type: %v", v.Type())
	}
	return nil
}
