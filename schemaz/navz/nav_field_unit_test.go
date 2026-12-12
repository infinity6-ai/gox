package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitField(t *testing.T) {
	type Address struct {
		Street string
	}

	type User struct {
		Name    string
		Address *Address
	}

	user := User{Name: "Bob"}

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"name": {
					Field: func() any { return &user.Name },
				},
				"address": {
					Object: func(read bool) map[string]*schemaz.Schema {
						if !read && user.Address == nil {
							user.Address = &Address{}
						}
						if read && user.Address == nil {
							return nil
						}
						return map[string]*schemaz.Schema{
							"street": {
								Field: func() any { return &user.Address.Street },
							},
						}
					},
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

	t.Run("returns pointer to value with GetField", func(t *testing.T) {
		val := navz.GetField(schema, "name")
		require.Equal(t, &user.Name, val)
	})

	t.Run("returns nil when target is nil with GetField", func(t *testing.T) {
		val := navz.GetField(schema, "non_existent")
		require.Nil(t, val)
	})

	t.Run("sets existing field with SetField", func(t *testing.T) {
		navz.SetField(schema, "Charlie", "name")
		require.Equal(t, "Charlie", user.Name)
	})

	t.Run("sets uninstantiated nested field with SetField via Fill", func(t *testing.T) {
		require.Nil(t, user.Address)
		navz.SetField(schema, "456 Elm St", "address", "street")
		require.NotNil(t, user.Address)
		require.Equal(t, "456 Elm St", user.Address.Street)
	})

	t.Run("panics when target is Object for GetField", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at : schema is Object", func() {
			navz.GetField(schema)
		})
	})

	t.Run("panics when target is Object for SetField", func(t *testing.T) {
		require.PanicsWithError(t, "Field is required at : schema is Object", func() {
			navz.SetField(schema, "val")
		})
	})

	t.Run("panics when target is Array for GetField", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at items: schema is Array", func() {
			navz.GetField(schema, "items")
		})
	})

	t.Run("panics when target is UrlValue for GetField", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_val: schema is UrlValue", func() {
			navz.GetField(schema, "url_val")
		})
	})

	t.Run("panics when target is UrlValues for GetField", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_vals: schema is UrlValues", func() {
			navz.GetField(schema, "url_vals")
		})
	})
}
