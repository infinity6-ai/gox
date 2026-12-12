package navz

import (
	"fmt"
	"strings"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func nav(s *schemaz.Schema, read bool, path ...any) *schemaz.Schema {
	ret := s
	currentPath := navPath{sb: strings.Builder{}}

	remStr := func(idx int) string {
		if idx+1 >= len(path) {
			return ""
		}
		return " (" + (&navPath{}).AppendAll(path[idx+1:]...).String() + ")"
	}

	for idx, p := range path {
		if ret == nil {
			return ret
		}
		switch v := p.(type) {
		case string:
			currentPath.AppendString(v)
			if ret.Object == nil {
				panic(fmt.Errorf("object is required to access %s%s: schema is %s", currentPath.String(), remStr(idx), ret.Type()))
			}
			obj := ret.Object(read)
			if obj == nil {
				return nil
			}
			ret = obj[v]

		case int:
			currentPath.AppendInt(v)
			if ret.Array == nil {
				panic(fmt.Errorf("array is required to access %s%s: schema is %s", currentPath.String(), remStr(idx), ret.Type()))
			}
			array := ret.Array()
			if array == nil || array.Get == nil {
				return nil
			}
			if v < 0 || (read && array.Len != nil && v >= array.Len()) {
				return nil
			}
			ret = array.Get(v, read)

		default:
			currentPath.AppendAny(v)
			panic(fmt.Errorf("unsupported %T at %s%s: %v", p, currentPath.String(), remStr(idx), p))
		}
	}
	return ret
}

func Nav(s *schemaz.Schema, path ...any) *schemaz.Schema {
	return nav(s, true, path...)
}

func Fill(s *schemaz.Schema, path ...any) *schemaz.Schema {
	return nav(s, false, path...)
}
