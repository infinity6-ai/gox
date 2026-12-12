package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitUrlString(t *testing.T) {
	num := 10.1
	nums := []float64{20.1, 20.2}

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"num": {
					UrlValue: func() *schemaz.Parser[string] {
						return &schemaz.Parser[string]{
							Format: func() (string, any) {
								return "10.1", num
							},
						}
					},
				},
				"nums": {
					UrlValues: func() *schemaz.Parser[[]string] {
						return &schemaz.Parser[[]string]{
							Format: func() ([]string, any) {
								return []string{"20.1", "20.2"}, nums
							},
						}
					},
				},
				"field": {
					Field: func() any { return &num },
				},
			}
		},
	}

	t.Run("returns string from UrlValue with GetUrlString", func(t *testing.T) {
		str := navz.GetUrlString(schema, "num")
		require.Equal(t, "10.1", str)
	})

	t.Run("returns empty string when target is nil with GetUrlString", func(t *testing.T) {
		str := navz.GetUrlString(schema, "missing")
		require.Equal(t, "", str)
	})

	t.Run("panics when target is UrlValues for GetUrlString", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at nums: schema is UrlValues", func() {
			navz.GetUrlString(schema, "nums")
		})
	})

	t.Run("panics when target is Field for GetUrlString", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at field: schema is Field", func() {
			navz.GetUrlString(schema, "field")
		})
	})
}
