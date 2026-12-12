package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func UrlStrings(s *schemaz.Schema, path ...any) []string {
	target := Nav(s, path...)
	if target == nil {
		return nil
	}
	if target.UrlValues != nil {
		p := target.UrlValues()
		if p != nil && p.Format != nil {
			strs, _ := p.Format()
			return strs
		}
		return nil
	}
	if target.UrlValue != nil {
		p := target.UrlValue()
		if p != nil && p.Format != nil {
			str, _ := p.Format()
			return []string{str}
		}
		return nil
	}
	panic(fmt.Errorf("[]string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
