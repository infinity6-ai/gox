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

// ParseReader reads the entire CSV from the given io.Reader and unmarshals it into the slice pointed to by v.
func ParseReader[S ~[]E, E any](r io.Reader, v *S, opts Options) error {
	if v == nil {
		return fmt.Errorf("destination slice pointer cannot be nil")
	}
	opts.fix()

	csvR := csv.NewReader(r)
	csvR.Comma = opts.Comma
	csvR.Comment = opts.Comment
	csvR.LazyQuotes = opts.LazyQuotes
	csvR.TrimLeadingSpace = opts.TrimLeadingSpace
	csvR.FieldsPerRecord = opts.FieldsPerRecord

	records, err := csvR.ReadAll()
	if err != nil {
		return fmt.Errorf("failed to read csv records: %w", err)
	}
	if len(records) == 0 {
		return nil
	}

	var headers []string
	var dataRows [][]string

	if len(opts.Headers) > 0 {
		headers = opts.Headers
		dataRows = records
	} else {
		headers = records[0]
		dataRows = records[1:]
	}

	return unmarshalRecords(headers, dataRows, v)
}

// ParseInto unmarshals the CSV data from blobz.Data into the slice pointer v.
func ParseInto[S ~[]E, E any, I blobz.Data](data I, v *S, opts Options) error {
	return ParseReader(blobz.New(data).NewReader(), v, opts)
}

func unmarshalRecords[S ~[]E, E any](headers []string, rows [][]string, v *S) error {
	var zero E
	typ := reflect.TypeOf(zero)
	isPtr := typ.Kind() == reflect.Ptr
	if isPtr {
		typ = typ.Elem()
	}

	isMap := typ.Kind() == reflect.Map

	for i, row := range rows {
		item := reflect.New(typ).Elem()

		var unmarshaled bool
		if u, ok := item.Addr().Interface().(RecordUnmarshaler); ok {
			if err := u.UnmarshalCSVRecord(headers, row); err != nil {
				return fmt.Errorf("failed to parse row %d: %w", i+1, err)
			}
			unmarshaled = true
		} else if u, ok := item.Interface().(RecordUnmarshaler); ok {
			if err := u.UnmarshalCSVRecord(headers, row); err != nil {
				return fmt.Errorf("failed to parse row %d: %w", i+1, err)
			}
			unmarshaled = true
		}

		if !unmarshaled {
			if isMap {
				if item.IsNil() {
					item.Set(reflect.MakeMap(typ))
				}
				err := unmarshalMap(headers, row, item)
				if err != nil {
					return fmt.Errorf("failed to parse row %d: %w", i+1, err)
				}
			} else if typ.Kind() == reflect.Struct {
				err := unmarshalStruct(headers, row, item)
				if err != nil {
					return fmt.Errorf("failed to parse row %d: %w", i+1, err)
				}
			} else {
				return fmt.Errorf("unsupported type %v: must be a struct, map, or implement RecordUnmarshaler", typ)
			}
		}

		if isPtr {
			ptr := reflect.New(typ)
			ptr.Elem().Set(item)
			*v = append(*v, ptr.Interface().(E))
		} else {
			*v = append(*v, item.Interface().(E))
		}
	}
	return nil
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

func unmarshalStruct(headers []string, row []string, structVal reflect.Value) error {
	typ := structVal.Type()

	fields := make(map[string]int)
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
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

		// Handle options like ignore (-)
		if name == "-" {
			continue
		}
		if idx := strings.Index(name, ","); idx != -1 {
			name = name[:idx]
		}

		fields[strings.ToLower(name)] = i
	}

	for i, valStr := range row {
		if i >= len(headers) {
			continue
		}
		header := headers[i]

		fieldIdx, ok := fields[strings.ToLower(header)]
		if !ok {
			continue // ignore unmapped columns
		}

		fieldVal := structVal.Field(fieldIdx)
		if err := setStringValue(fieldVal, valStr); err != nil {
			return fmt.Errorf("column %q: %w", header, err)
		}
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
