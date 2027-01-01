package flowzio

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/errorz/must"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziocsv"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziogzip"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziondjson"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziotext"
)

type coderKey struct {
	name string
	typ  reflect.Type
}

var (
	registryMu sync.RWMutex
	decorators = make(map[string]*flowziospec.Decorator)
	coders     = make(map[coderKey]any)
)

func normalizeName(name string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "."))
}

// Serial bundles a paired Serializer and Deserializer for a resolved format and decorator chain.
type Serial[T any] struct {
	Serializer   *Serializer[T]
	Deserializer *Deserializer[T]
}

// RegisterDecorator registers a named stream Decorator (compressor/decompressor).
func RegisterDecorator(name string, decorator *flowziospec.Decorator) {
	if decorator == nil {
		panic("decorator cannot be nil")
	}
	cleanName := normalizeName(name)

	registryMu.Lock()
	defer registryMu.Unlock()
	decorators[cleanName] = decorator
}

func getDecorator(cleanName string) (*flowziospec.Decorator, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	d, ok := decorators[cleanName]
	return d, ok
}

func getCoder(key coderKey) (any, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	c, ok := coders[key]
	return c, ok
}

// GetDecoratorByName retrieves a registered Decorator by name (e.g. "gz", "gzip").
func GetDecoratorByName(name string) (*flowziospec.Decorator, error) {
	cleanName := normalizeName(name)

	if d, ok := getDecorator(cleanName); ok {
		return d, nil
	}

	// Built-in fallback: Gzip
	switch cleanName {
	case "gz", "gzip":
		return flowziogzip.NewDecorator(), nil
	}

	return nil, fmt.Errorf("decorator not found for %q", name)
}

// MustGetDecoratorByName retrieves a registered Decorator by name or panics.
func MustGetDecoratorByName(name string) *flowziospec.Decorator {
	return must.Must(GetDecoratorByName(name))
}

// RegisterCoder registers a named Coder for type T (e.g. "json", "csv").
func RegisterCoder[T any](name string, coder *flowziospec.Coder[T]) {
	if coder == nil {
		panic("coder cannot be nil")
	}
	cleanName := normalizeName(name)
	var zero T
	typ := reflect.TypeOf(&zero).Elem()

	registryMu.Lock()
	defer registryMu.Unlock()
	coders[coderKey{name: cleanName, typ: typ}] = coder
}

// GetCoderByName retrieves a Coder for name and type T.
func GetCoderByName[T any](name string) (*flowziospec.Coder[T], error) {
	cleanName := normalizeName(name)
	var zero T
	typ := reflect.TypeOf(&zero).Elem()

	if c, ok := getCoder(coderKey{name: cleanName, typ: typ}); ok {
		return c.(*flowziospec.Coder[T]), nil
	}

	// Built-in fallbacks
	switch cleanName {
	case "json", "jsonl", "ndjson":
		return flowziondjson.NewCoder[T](), nil
	case "csv":
		return flowziocsv.NewCoder[T](flowziocsv.Options{}), nil
	case "tsv":
		return flowziocsv.NewCoder[T](flowziocsv.Options{Comma: optionalz.Present[rune]('\t')}), nil
	case "txt", "text", "log", "lines":
		return flowziotext.NewCoder[T](), nil
	}

	return nil, fmt.Errorf("coder not found for format %q and type %v", name, typ)
}

// MustGetCoderByName retrieves a Coder by name or panics.
func MustGetCoderByName[T any](name string) *flowziospec.Coder[T] {
	return must.Must(GetCoderByName[T](name))
}

// ByExt resolves compression decorators and format coders by peeling filename extensions from right to left.
// If force is non-nil, force is returned immediately without resolution.
func ByExt[T any](force *Serial[T], name string) (*Serial[T], error) {
	if force != nil {
		return force, nil
	}
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("name cannot be empty")
	}

	var writerDecs []flowziospec.WriterDecorator
	var readerDecs []flowziospec.ReaderDecorator

	current := strings.TrimSpace(name)
	for {
		ext := filepath.Ext(current)
		if ext == "" {
			// If there is no dot, test if current itself is a registered format name
			coder, err := GetCoderByName[T](current)
			if err == nil && coder != nil {
				return &Serial[T]{
					Serializer:   NewSerial(coder.Encoder, writerDecs...),
					Deserializer: NewDeserial(coder.Decoder, readerDecs...),
				}, nil
			}
			return nil, fmt.Errorf("unsupported format or extension for %q", name)
		}

		cleanExt := strings.TrimPrefix(ext, ".")
		current = strings.TrimSuffix(current, ext)

		// 1. Check if cleanExt is a registered decorator (e.g. "gz")
		dec, err := GetDecoratorByName(cleanExt)
		if err == nil && dec != nil {
			if dec.Writer != nil {
				writerDecs = append(writerDecs, dec.Writer)
			}
			if dec.Reader != nil {
				readerDecs = append(readerDecs, dec.Reader)
			}
			continue
		}

		// 2. Check if cleanExt is a registered coder (e.g. "ndjson", "json")
		coder, err := GetCoderByName[T](cleanExt)
		if err == nil && coder != nil {
			return &Serial[T]{
				Serializer:   NewSerial(coder.Encoder, writerDecs...),
				Deserializer: NewDeserial(coder.Decoder, readerDecs...),
			}, nil
		}

		return nil, fmt.Errorf("unknown extension or format %q in path %q", cleanExt, name)
	}
}

// MustByExt resolves compression decorators and format coders by extension or panics.
func MustByExt[T any](force *Serial[T], name string) *Serial[T] {
	return must.Must(ByExt(force, name))
}
