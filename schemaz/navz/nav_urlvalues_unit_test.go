package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitUrlValues(t *testing.T) {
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

	t.Run("returns string slice and raw slice from UrlValues", func(t *testing.T) {
		strs, val := navz.UrlValues(schema, "nums")
		require.Equal(t, []string{"20.1", "20.2"}, strs)
		require.Equal(t, []float64{20.1, 20.2}, val)
	})

	t.Run("returns wrapped string slice and raw value from UrlValue", func(t *testing.T) {
		strs, val := navz.UrlValues(schema, "num")
		require.Equal(t, []string{"10.1"}, strs)
		require.Equal(t, 10.1, val)
	})

	t.Run("returns nil, nil when target is nil", func(t *testing.T) {
		strs, val := navz.UrlValues(schema, "missing")
		require.Nil(t, strs)
		require.Nil(t, val)
	})

	t.Run("panics when target is Field", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at field: schema is Field", func() {
			navz.UrlValues(schema, "field")
		})
	})
}
