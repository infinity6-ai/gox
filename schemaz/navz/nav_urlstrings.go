package navz

import (
	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func GetUrlStrings(s *schemaz.Schema, path ...any) []string {
	strs, _ := GetUrlValues(s, path...)
	return strs
}
