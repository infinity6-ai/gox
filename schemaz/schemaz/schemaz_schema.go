package schemaz

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/infinity6-ai/gox/commonz/slicez"
)

type Desc struct {
	Name     string            `json:"name"`
	Summary  string            `json:"summary"`
	Markdown string            `json:"markdown"`
	Labels   map[string]string `json:"labels"`
}

type Array struct {
	Len func() int
	Get func(idx int, read bool) *Schema
}

type Schema struct {
	// Documentation Metadata (ignored by JSON, used by your generator)
	Desc *Desc

	// Mutually exclusive data bindings (returning pointers for 2-way binding)
	Field     func() any
	Object    func(read bool) map[string]*Schema
	Array     func() *Array
	UrlValue  func() *Parser[string]
	UrlValues func() *Parser[[]string]
}

func (s *Schema) Type() string {
	if s == nil {
		return "nil"
	}
	if s.Object != nil {
		return "Object"
	}
	if s.Array != nil {
		return "Array"
	}
	if s.Field != nil {
		return "Field"
	}
	if s.UrlValue != nil {
		return "UrlValue"
	}
	if s.UrlValues != nil {
		return "UrlValues"
	}
	return "Unknown"
}

// =====================================
// MARSHAL (Writing to JSON)
// =====================================

func (s *Schema) MarshalJSON() ([]byte, error) {
	if s.Object != nil {
		// json.Marshal automatically calls MarshalJSON on the *Schema values
		return json.Marshal(s.Object(true))
	}
	if s.Array != nil {
		arr := s.Array()
		if arr == nil {
			return []byte("null"), nil
		}
		if arr.Len == nil {
			panic("len func is required")
		}
		l := arr.Len()
		out := make([]*Schema, l)
		for i := 0; i < l; i++ {
			out[i] = arr.Get(i, true)
		}
		// Marshaling a slice of *Schema triggers recursive MarshalJSON
		return json.Marshal(out)
	}
	if s.Field != nil {
		return json.Marshal(s.Field())
	}
	if s.UrlValue != nil {
		f, _ := s.UrlValue().Format()
		return json.Marshal([]string{f})
	}
	if s.UrlValues != nil {
		f, _ := s.UrlValues().Format()
		return json.Marshal(f)
	}
	return []byte("null"), nil
}

// =====================================
// UNMARSHAL (Reading from JSON)
// =====================================

func (s *Schema) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	if s.Object != nil {
		return s.unmarshalJSONObject(data)
	}
	if s.Array != nil {
		return s.unmarshalJSONArray(data)
	}
	if s.Field != nil {
		return json.Unmarshal(data, s.Field())
	}
	if s.UrlValue != nil {
		return s.unmarshalJSONUrlValue(data)
	}
	if s.UrlValues != nil {
		return s.unmarshalJSONUrlValues(data)
	}
	return fmt.Errorf("schema must have one field set (Object, Array, Field, UrlValue, UrlValues)")
}

func (s *Schema) unmarshalJSONObject(data []byte) error {
	m := s.Object(false)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for k, schemaNode := range m {
		if rawVal, exists := raw[k]; exists {
			if err := json.Unmarshal(rawVal, schemaNode); err != nil {
				return fmt.Errorf("error parsing key %q: %w", k, err)
			}
		}
	}
	return nil
}

func (s *Schema) unmarshalJSONArray(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}

	arr := s.Array()

	// We iterate backwards to give the schema implementation an opportunity to
	// grow its underlying slice to the correct size from the beginning. The first
	// index seen will be the largest (len-1), allowing for a single allocation
	// to the final size.
	for i, raw := range slices.Backward(raws) {
		schemaNode := arr.Get(i, false)
		if schemaNode == nil {
			continue
		}
		if err := json.Unmarshal(raw, schemaNode); err != nil {
			return fmt.Errorf("error parsing index %d: %w", i, err)
		}
	}
	return nil
}

func (s *Schema) unmarshalJSONUrlValue(data []byte) error {
	if len(data) == 0 {
		panic("data must not be empty")
	}
	parser := s.UrlValue().Parse
	var strs []string
	if err := json.Unmarshal(data, &strs); err != nil {
		var str string
		if errStr := json.Unmarshal(data, &str); errStr != nil {
			return err
		}
		parser(str)
		return nil
	}
	if len(strs) == 0 {
		parser("")
	} else {
		parser(strs[0])
	}
	return nil
}

func (s *Schema) unmarshalJSONUrlValues(data []byte) error {
	if len(data) == 0 {
		panic("data must not be empty")
	}
	parser := s.UrlValues().Parse
	var strs []string
	if err := json.Unmarshal(data, &strs); err != nil {
		return err
	}
	parser(strs)
	return nil
}

type ArrayOptions[S ~[]E, E any] struct {
	Slice      func() *S
	NewElement func(idx int) E
	Get        func(idx int, element *E) *Schema
}

func NewArray[S ~[]E, E any](opts ArrayOptions[S, E]) func() *Array {
	if opts.NewElement == nil {
		opts.NewElement = func(idx int) E {
			var z E
			return z
		}
	}
	return func() *Array {
		s := opts.Slice()
		return &Array{
			Len: func() int { return len(*s) },
			Get: func(idx int, read bool) *Schema {
				if read {
					element := slicez.GetOptional(*s, idx)
					if !element.IsPresent() {
						return nil
					}
				} else {
					if *s == nil {
						*s = []E{}
					}
					oldLen := len(*s)
					*s = slicez.GrowLenTo(*s, idx+1)
					for i := oldLen; i < len(*s); i++ {
						(*s)[i] = opts.NewElement(i)
					}
				}
				return opts.Get(idx, &(*s)[idx])
			},
		}
	}
}
