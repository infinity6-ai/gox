package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func GetUrlValue(s *schemaz.Schema, path ...any) (string, any) {
	target := Nav(s, path...)
	if target == nil {
		return "", nil
	}
	if target.UrlValue != nil {
		return target.UrlValue().Format()
	}
	panic(fmt.Errorf("string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}

func SetUrlValue(s *schemaz.Schema, val string, path ...any) {
	target := Fill(s, path...)
	if target == nil {
		panic(fmt.Errorf("cannot set url value at %s: schema is nil", FormatPath(path...)))
	}
	if target.UrlValue == nil {
		panic(fmt.Errorf("UrlValue is required at %s: schema is %s", FormatPath(path...), target.Type()))
	}
	target.UrlValue().Parse(val)
}
