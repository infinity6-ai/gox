package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitUrlStrings(t *testing.T) {
	name := "Alice"

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"url_val": {
					UrlValue: func() *schemaz.Parser[string] {
						return &schemaz.Parser[string]{
							Format: func() (string, any) {
								return "hello", "hello"
							},
						}
					},
				},
				"url_vals": {
					UrlValues: func() *schemaz.Parser[[]string] {
						return &schemaz.Parser[[]string]{
							Format: func() ([]string, any) {
								return []string{"v1", "v2"}, []string{"v1", "v2"}
							},
						}
					},
				},
				"name": {
					Field: func() any { return &name },
				},
				"items": {
					Array: func() *schemaz.Array {
						return &schemaz.Array{
							Len: func() int { return 0 },
							Get: func(idx int, read bool) *schemaz.Schema { return nil },
						}
					},
				},
			}
		},
	}

	t.Run("returns slice from UrlValues", func(t *testing.T) {
		got := navz.UrlStrings(schema, "url_vals")
		require.Equal(t, []string{"v1", "v2"}, got)
	})

	t.Run("returns nil when target is nil", func(t *testing.T) {
		require.Nil(t, navz.UrlStrings(schema, "missing"))
	})

	t.Run("panics when target is UrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at url_val: schema is UrlValue", func() {
			navz.UrlStrings(schema, "url_val")
		})
	})

	t.Run("panics when target is Field", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at name: schema is Field", func() {
			navz.UrlStrings(schema, "name")
		})
	})

	t.Run("panics when target is Object", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at : schema is Object", func() {
			navz.UrlStrings(schema)
		})
	})

	t.Run("panics when target is Array", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at items: schema is Array", func() {
			navz.UrlStrings(schema, "items")
		})
	})
}
