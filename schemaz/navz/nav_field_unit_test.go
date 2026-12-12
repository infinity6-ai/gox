package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitField(t *testing.T) {
	type User struct {
		Name string
	}

	user := User{Name: "Bob"}

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"name": {
					Field: func() any { return &user.Name },
				},
				"items": {
					Array: func() *schemaz.Array {
						return &schemaz.Array{
							Len: func() int { return 0 },
							Get: func(idx int, read bool) *schemaz.Schema { return nil },
						}
					},
				},
				"url_val": {
					UrlValue: func() *schemaz.Parser[string] {
						return &schemaz.Parser[string]{}
					},
				},
				"url_vals": {
					UrlValues: func() *schemaz.Parser[[]string] {
						return &schemaz.Parser[[]string]{}
					},
				},
			}
		},
	}

	t.Run("returns pointer to value for Field", func(t *testing.T) {
		val := navz.Field(schema, "name")
		require.Equal(t, &user.Name, val)
	})

	t.Run("returns nil when target is nil", func(t *testing.T) {
		val := navz.Field(schema, "non_existent")
		require.Nil(t, val)
	})

	t.Run("panics when target is Object", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at : schema is Object", func() {
			navz.Field(schema)
		})
	})

	t.Run("panics when target is Array", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at items: schema is Array", func() {
			navz.Field(schema, "items")
		})
	})

	t.Run("panics when target is UrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_val: schema is UrlValue", func() {
			navz.Field(schema, "url_val")
		})
	})

	t.Run("panics when target is UrlValues", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_vals: schema is UrlValues", func() {
			navz.Field(schema, "url_vals")
		})
	})
}
