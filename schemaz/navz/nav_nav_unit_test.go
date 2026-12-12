package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/commonz/slicez"
	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitNav(t *testing.T) {
	type Address struct {
		Street string
	}

	type User struct {
		Name      string
		Address   *Address
		Addresses []Address
	}

	user := User{
		Name: "Alice",
		Addresses: []Address{
			{Street: "123 Main St"},
		},
	}

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"name": {
					Field: func() any { return &user.Name },
				},
				"address": {
					Object: func(read bool) map[string]*schemaz.Schema {
						if !read {
							if user.Address == nil {
								user.Address = &Address{}
							}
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
				"addresses": {
					Array: func() *schemaz.Array {
						return &schemaz.Array{
							Len: func() int { return len(user.Addresses) },
							Get: func(idx int, read bool) *schemaz.Schema {
								if read {
									if idx < 0 || idx >= len(user.Addresses) {
										return nil
									}
								} else {
									user.Addresses = slicez.GrowLenTo(user.Addresses, idx+1)
								}
								return &schemaz.Schema{
									Object: func(read bool) map[string]*schemaz.Schema {
										return map[string]*schemaz.Schema{
											"street": {
												Field: func() any { return &user.Addresses[idx].Street },
											},
										}
									},
								}
							},
						}
					},
				},
			}
		},
	}

	t.Run("successful retrieval of field with Nav", func(t *testing.T) {
		target := navz.Nav(schema, "addresses", 0, "street")
		require.NotNil(t, target)
		require.Equal(t, "Field", target.Type())
	})

	t.Run("returns nil on uninstantiated pointer with Nav", func(t *testing.T) {
		require.Nil(t, user.Address)
		target := navz.Nav(schema, "address", "street")
		require.Nil(t, target)
	})

	t.Run("instantiates nil pointer with Fill", func(t *testing.T) {
		require.Nil(t, user.Address)
		target := navz.Fill(schema, "address", "street")
		require.NotNil(t, target)
		require.NotNil(t, user.Address)
	})

	t.Run("returns nil on out of bounds array with Nav", func(t *testing.T) {
		target := navz.Nav(schema, "addresses", 5, "street")
		require.Nil(t, target)
	})

	t.Run("grows array with Fill", func(t *testing.T) {
		origLen := len(user.Addresses)
		target := navz.Fill(schema, "addresses", 5, "street")
		require.NotNil(t, target)
		require.Greater(t, len(user.Addresses), origLen)
	})

	t.Run("panics when accessing property on non-object at tail", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first: schema is Field", func() {
			navz.Nav(schema, "name", "first")
		})
	})

	t.Run("panics when accessing property on non-object in middle", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first (sub): schema is Field", func() {
			navz.Nav(schema, "name", "first", "sub")
		})
	})

	t.Run("panics when accessing index on non-array at tail", func(t *testing.T) {
		require.PanicsWithError(t, "array is required to access name[0]: schema is Field", func() {
			navz.Nav(schema, "name", 0)
		})
	})

	t.Run("panics on unsupported path type", func(t *testing.T) {
		require.PanicsWithError(t, "unsupported float64 at 1.5: 1.5", func() {
			navz.Nav(schema, 1.5)
		})
	})
}
