package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func GetUrlValues(s *schemaz.Schema, path ...any) ([]string, any) {
	target := Nav(s, path...)
	if target == nil {
		return nil, nil
	}
	if target.UrlValues != nil {
		return target.UrlValues().Format()
	}
	panic(fmt.Errorf("[]string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}

func SetUrlValues(s *schemaz.Schema, offset int, values []string, path ...any) {
	target := Fill(s, path...)
	if target == nil {
		panic(fmt.Errorf("cannot set url values at %s: schema is nil", FormatPath(path...)))
	}
	if target.UrlValues == nil {
		panic(fmt.Errorf("UrlValues is required at %s: schema is %s", FormatPath(path...), target.Type()))
	}
	p := target.UrlValues()
	if p == nil || p.Parse == nil {
		panic(fmt.Errorf("UrlValues Parse func is nil at %s", FormatPath(path...)))
	}
	var existing []string
	if p.Format != nil {
		existing, _ = p.Format()
	}
	var updated []string
	if offset == -1 {
		updated = append(existing, values...)
	} else if offset >= 0 {
		newLen := len(existing)
		if offset+len(values) > newLen {
			newLen = offset + len(values)
		}
		updated = make([]string, newLen)
		copy(updated, existing)
		copy(updated[offset:], values)
	} else {
		panic(fmt.Errorf("invalid offset %d at %s", offset, FormatPath(path...)))
	}
	p.Parse(updated)
}
