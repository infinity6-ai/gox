package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func UrlValue(s *schemaz.Schema, path ...any) (string, any) {
	target := Nav(s, path...)
	if target == nil {
		return "", nil
	}
	if target.UrlValue != nil {
		return target.UrlValue().Format()
	}
	panic(fmt.Errorf("string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
