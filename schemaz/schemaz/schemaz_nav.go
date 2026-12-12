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

func (n *navPath) AppendAny(v any) {
	if n.sb.Len() > 0 {
		n.sb.WriteRune('.')
	}
	n.sb.WriteString(fmt.Sprintf("%v", v))
}

func (n *navPath) AppendAll(path ...any) *navPath {
	for _, p := range path {
		switch v := p.(type) {
		case string:
			n.AppendString(v)
		case int:
			n.AppendInt(v)
		default:
			n.AppendAny(v)
		}
	}
	return n
}

func (n *navPath) String() string {
	return n.sb.String()
}

func FormatPath(path ...any) string {
	return (&navPath{}).AppendAll(path...).String()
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

func (s *Schema) Nav(path ...any) *Schema {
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
			obj := ret.Object(true)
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
			if v < 0 || (array.Len != nil && v >= array.Len()) {
				return nil
			}
			ret = array.Get(v, true)

		default:
			currentPath.AppendAny(v)
			panic(fmt.Errorf("unsupported %T at %s%s: %v", p, currentPath.String(), remStr(idx), p))
		}
	}
	return ret
}

func (s *Schema) NavAny(path ...any) any {
	target := s.Nav(path...)
	if target == nil {
		return nil
	}
	if target.Field != nil {
		return target.Field()
	}
	panic(fmt.Errorf("value is required at %s: schema is %s", FormatPath(path...), target.Type()))
}

func (s *Schema) NavStrings(path ...any) []string {
	target := s.Nav(path...)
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
	if target.Field != nil {
		v := target.Field()
		if v == nil {
			return nil
		}
		switch val := v.(type) {
		case *[]string:
			if val == nil {
				return nil
			}
			return *val
		case []string:
			return val
		case *string:
			if val == nil {
				return nil
			}
			return []string{*val}
		case string:
			return []string{val}
		default:
			panic(fmt.Errorf("[]string is required at %s: value is %T", FormatPath(path...), v))
		}
	}
	panic(fmt.Errorf("[]string is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
