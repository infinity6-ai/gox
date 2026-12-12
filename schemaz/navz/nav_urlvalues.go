package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func UrlValues(s *schemaz.Schema, path ...any) ([]string, any) {
	target := Nav(s, path...)
	if target == nil {
		return nil, nil
	}
	if target.UrlValues != nil {
		return target.UrlValues().Format()
	}
	if target.UrlValue != nil {
		str, val := target.UrlValue().Format()
		return []string{str}, val
	}
	panic(fmt.Errorf("[]string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
