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
	if target.UrlValues != nil {
		strs, raw := target.UrlValues().Format()
		if len(strs) > 0 {
			return strs[0], raw
		}
		return "", raw
	}
	panic(fmt.Errorf("string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
