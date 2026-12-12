package navz

import (
	"fmt"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
)

func Field(s *schemaz.Schema, path ...any) any {
	target := Nav(s, path...)
	if target == nil {
		return nil
	}
	if target.Field != nil {
		return target.Field()
	}
	panic(fmt.Errorf("value is required at %s: schema is %s", FormatPath(path...), target.Type()))
}
