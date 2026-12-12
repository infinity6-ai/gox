package navz

import (
	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func UrlStrings(s *schemaz.Schema, path ...any) []string {
	strs, _ := UrlValues(s, path...)
	return strs
}
