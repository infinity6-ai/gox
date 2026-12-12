package navz

import (
	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func GetUrlString(s *schemaz.Schema, path ...any) string {
	str, _ := GetUrlValue(s, path...)
	return str
}
