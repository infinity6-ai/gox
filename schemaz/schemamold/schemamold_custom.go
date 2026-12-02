package schemamold

import (
	"reflect"
	"strings"

	"github.com/infinity6-ai/gox/commonz/validation/checker"
	"github.com/infinity6-ai/gox/schemaz/typeastz"
)

// KindToJsonTyp maps a reflect.Kind to a canonical typeastz.JsonTyp.
func KindToJsonTyp(k reflect.Kind) string {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return typeastz.JsonTypNumber
	case reflect.String:
		return typeastz.JsonTypString
	case reflect.Bool:
		return typeastz.JsonTypBoolean
	case reflect.Slice, reflect.Array:
		return typeastz.JsonTypArray
	case reflect.Map, reflect.Struct:
		return typeastz.JsonTypObject
	default:
		return ""
	}
}

// JsTypeToJsonTyp maps a JS type string or reflect.Kind to a canonical typeastz.JsonTyp.
func JsTypeToJsonTyp(jsType string, k reflect.Kind) string {
	switch jsType {
	case typeastz.TypString, typeastz.TypTime:
		return typeastz.JsonTypString
	case typeastz.TypNumber:
		return typeastz.JsonTypNumber
	case typeastz.TypBoolean:
		return typeastz.JsonTypBoolean
	case typeastz.TypObject, typeastz.TypFileStat:
		return typeastz.JsonTypObject
	default:
		if strings.HasPrefix(jsType, "Array<") || strings.HasSuffix(jsType, "[]") {
			return typeastz.JsonTypArray
		}
		if strings.HasPrefix(jsType, "Record<") {
			return typeastz.JsonTypObject
		}
		return KindToJsonTyp(k)
	}
}

func Resolve(v any) (*typeastz.Typedef, *typeastz.Typedefs) {
	rv := reflect.ValueOf(v)
	if ct, ok := v.(typeastz.CustomType); ok {
		td, tds := ct.CustomType()
		return validate(td, tds, rv)
	}
	if ct, ok := v.(typeastz.JSTypedef); ok {
		td, tds := ct.JSTypedef()
		return validate(td, tds, rv)
	}

	if ct, ok := v.(typeastz.CustomTypeSimple); ok {
		return fillSimple(ct.CustomTypeSimple(), rv), nil
	}
	if ct, ok := v.(typeastz.JSType); ok {
		return fillSimple(ct.JSType(), rv), nil
	}

	if rv.IsValid() && rv.Kind() != reflect.Ptr {
		ptr := reflect.New(rv.Type())
		ptr.Elem().Set(rv)
		if ct, ok := ptr.Interface().(typeastz.CustomType); ok {
			td, tds := ct.CustomType()
			return validate(td, tds, rv)
		}
		if ct, ok := ptr.Interface().(typeastz.JSTypedef); ok {
			td, tds := ct.JSTypedef()
			return validate(td, tds, rv)
		}
		if ct, ok := ptr.Interface().(typeastz.CustomTypeSimple); ok {
			return fillSimple(ct.CustomTypeSimple(), rv), nil
		}
		if ct, ok := ptr.Interface().(typeastz.JSType); ok {
			return fillSimple(ct.JSType(), rv), nil
		}
	}

	return nil, nil
}

func fillSimple(typ string, rv reflect.Value) *typeastz.Typedef {
	underlying := rv
	for underlying.IsValid() && (underlying.Kind() == reflect.Pointer || underlying.Kind() == reflect.Interface) {
		underlying = underlying.Elem()
	}
	var k reflect.Kind
	if underlying.IsValid() {
		k = underlying.Kind()
	}
	return &typeastz.Typedef{
		Head: &typeastz.Tuple{
			Typ:     typ,
			JsonTyp: JsTypeToJsonTyp(typ, k),
			GoTyp:   rv.Type().String(),
		},
	}
}

func validate(typedef *typeastz.Typedef, typedefs *typeastz.Typedefs, rv reflect.Value) (*typeastz.Typedef, *typeastz.Typedefs) {
	checker.StrNotEmpty(typedef.Head.GoTyp, "GoTyp is required")

	underlying := rv
	for underlying.IsValid() && (underlying.Kind() == reflect.Pointer || underlying.Kind() == reflect.Interface) {
		underlying = underlying.Elem()
	}

	if typedef.Head.JsonTyp == "" {
		var k reflect.Kind
		if underlying.IsValid() {
			k = underlying.Kind()
		}
		typedef.Head.JsonTyp = JsTypeToJsonTyp(typedef.Head.Typ, k)
	}

	if typedefs != nil && typedef.Head.JsonTyp != "" {
		for _, d := range typedefs.All() {
			if d != nil && d.Head != nil && d.Head.JsonTyp == "" && d.Head.Name == typedef.Head.Typ {
				d.Head.JsonTyp = typedef.Head.JsonTyp
			}
		}
	}

	return typedef, typedefs
}
