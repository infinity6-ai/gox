package navz

import (
	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func UrlString(s *schemaz.Schema, path ...any) string {
	str, _ := UrlValue(s, path...)
	return str
}
