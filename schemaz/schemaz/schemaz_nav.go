package schemaz

import "fmt"

func (s *Schema) Get(path ...any) *Schema {
	ret := s
	for _, p := range path {
		if ret == nil {
			return ret
		}
		switch v := p.(type) {
		case string:
			obj := ret.Object(true)
			if obj == nil {
				return nil
			}
			ret = obj[v]
		case int:
			array := ret.Array()
			ret = array.Get(v, true)
		default:
			panic(fmt.Errorf("unsupported %T: %s", p, p))
		}
	}
	return ret
}
