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
		p := target.UrlValues()
		if p == nil || p.Format == nil {
			return nil, nil
		}
		return p.Format()
	}
	if target.UrlValue != nil {
		p := target.UrlValue()
		if p == nil || p.Format == nil {
			return nil, nil
		}
		str, val := p.Format()
		return []string{str}, val
	}
	panic(fmt.Errorf("[]string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
