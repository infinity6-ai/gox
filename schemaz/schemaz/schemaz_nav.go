package schemaz

import (
	"fmt"
	"strings"

	"github.com/infinity6-ai/gox/commonz/strconvz"
)

type navPath struct {
	sb strings.Builder
}

func (n *navPath) AppendString(v string) {
	if n.sb.Len() > 0 {
		n.sb.WriteRune('.')
	}
	n.sb.WriteString(v)
}

func (n *navPath) AppendInt(v int) {
	n.sb.WriteRune('[')
	n.sb.WriteString(strconvz.FormatNumber(v))
	n.sb.WriteRune(']')
}

func (n *navPath) AppendAll(path ...any) *navPath {
	for _, p := range path {
		switch v := p.(type) {
		case string:
			n.AppendString(v)
		case int:
			n.AppendInt(v)
		default:
			panic(fmt.Errorf("unsupported %T at %s: %v", p, n, p))
		}
	}
	return n
}

func (n *navPath) String() string {
	return n.sb.String()
}

func FormatPath(path ...any) string {
	var sb strings.Builder
	for _, p := range path {
		switch v := p.(type) {
		case string:
			if sb.Len() > 0 {
				sb.WriteByte('.')
			}
			sb.WriteString(v)
		case int:
			sb.WriteString(fmt.Sprintf("[%d]", v))
		default:
			if sb.Len() > 0 {
				sb.WriteByte('.')
			}
			sb.WriteString(fmt.Sprintf("%v", v))
		}
	}
	return sb.String()
}

func (s *Schema) Type() string {
	if s == nil {
		return "nil"
	}
	if s.Object != nil {
		return "Object"
	}
	if s.Array != nil {
		return "Array"
	}
	if s.Field != nil {
		return "Field"
	}
	if s.UrlValue != nil {
		return "UrlValue"
	}
	if s.UrlValues != nil {
		return "UrlValues"
	}
	return "Unknown"
}

func (s *Schema) Get(path ...any) *Schema {
	ret := s
	fullPath := FormatPath(path...)
	rem := navPath{sb: strings.Builder{}}
	currentPath := navPath{sb: strings.Builder{}}
	for idx, p := range path {
		if ret == nil {
			return ret
		}
		switch v := p.(type) {
		case string:
			currentPath.AppendString(v)
			if ret.Object == nil {
				panic(fmt.Errorf("object is required to access %s (%s): schema is %s", fullPath, rem.AppendAll(path[idx:]), ret.Type()))
			}
			obj := ret.Object(true)
			if obj == nil {
				return nil
			}
			ret = obj[v]
		case int:
			currentPath.AppendInt(v)
			if ret.Array == nil {
				panic(fmt.Errorf("array is required to access %s (%s): schema is %s", fullPath, rem.AppendAll(path[idx:]), ret.Type()))
			}
			array := ret.Array()
			if array == nil || array.Get == nil {
				return nil
			}
			if v < 0 || (array.Len != nil && v >= array.Len()) {
				return nil
			}
			ret = array.Get(v, true)
		default:
			panic(fmt.Errorf("unsupported %T at %s: %v", p, fullPath, p))
		}
	}
	return ret
}
