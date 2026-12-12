package navz

import (
	"fmt"
	"reflect"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func GetField(s *schemaz.Schema, path ...any) any {
	target := Nav(s, path...)
	if target == nil {
		return nil
	}
	if target.Field != nil {
		return target.Field()
	}
	panic(fmt.Errorf("value is required at %s: schema is %s", FormatPath(path...), target.Type()))
}

func SetField(s *schemaz.Schema, val any, path ...any) {
	target := Fill(s, path...)
	if target == nil {
		panic(fmt.Errorf("cannot set field at %s: schema is nil", FormatPath(path...)))
	}
	if target.Field == nil {
		panic(fmt.Errorf("Field is required at %s: schema is %s", FormatPath(path...), target.Type()))
	}
	ptr := target.Field()
	if ptr == nil {
		panic(fmt.Errorf("cannot set nil field pointer at %s", FormatPath(path...)))
	}
	rv := reflect.ValueOf(ptr)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		panic(fmt.Errorf("cannot set non-pointer field at %s", FormatPath(path...)))
	}
	valRv := reflect.ValueOf(val)
	if !valRv.IsValid() {
		rv.Elem().Set(reflect.Zero(rv.Elem().Type()))
		return
	}
	if valRv.Type().AssignableTo(rv.Elem().Type()) {
		rv.Elem().Set(valRv)
	} else if valRv.Type().ConvertibleTo(rv.Elem().Type()) {
		rv.Elem().Set(valRv.Convert(rv.Elem().Type()))
	} else {
		panic(fmt.Errorf("cannot assign %T to field %T at %s", val, rv.Elem().Interface(), FormatPath(path...)))
	}
}
