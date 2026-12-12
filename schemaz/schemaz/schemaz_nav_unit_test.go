package schemaz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitFormatPath(t *testing.T) {
	type testScenario struct {
		path []any
		want string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := schemaz.FormatPath(s.path...)
		require.Equal(t, s.want, got)
	}

	t.Run("empty path", func(t *testing.T) {
		check(t, testScenario{
			path: []any{},
			want: "",
		})
	})

	t.Run("single string", func(t *testing.T) {
		check(t, testScenario{
			path: []any{"user"},
			want: "user",
		})
	})

	t.Run("nested object properties", func(t *testing.T) {
		check(t, testScenario{
			path: []any{"user", "address", "street"},
			want: "user.address.street",
		})
	})

	t.Run("array index after property", func(t *testing.T) {
		check(t, testScenario{
			path: []any{"users", 0, "name"},
			want: "users[0].name",
		})
	})

	t.Run("leading array index", func(t *testing.T) {
		check(t, testScenario{
			path: []any{0, "name"},
			want: "[0].name",
		})
	})

	t.Run("multidimensional array index", func(t *testing.T) {
		check(t, testScenario{
			path: []any{"matrix", 1, 2},
			want: "matrix[1][2]",
		})
	})
}

func TestUnitSchemaNavGet(t *testing.T) {
	type Address struct {
		Street string
	}

	type User struct {
		Name      string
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
				"addresses": {
					Array: func() *schemaz.Array {
						return &schemaz.Array{
							Len: func() int { return len(user.Addresses) },
							Get: func(idx int, read bool) *schemaz.Schema {
								if idx < 0 || idx >= len(user.Addresses) {
									return nil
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

	t.Run("successful retrieval of field", func(t *testing.T) {
		target := schema.Get("addresses", 0, "street")
		require.NotNil(t, target)
		require.Equal(t, "Field", target.Type())
	})

	t.Run("returns nil on non-existent object key", func(t *testing.T) {
		target := schema.Get("missing")
		require.Nil(t, target)
	})

	t.Run("returns nil on out of bounds array index", func(t *testing.T) {
		target := schema.Get("addresses", 5, "street")
		require.Nil(t, target)
	})

	t.Run("returns nil on negative array index", func(t *testing.T) {
		target := schema.Get("addresses", -1, "street")
		require.Nil(t, target)
	})

	t.Run("panics when accessing property on non-object at tail", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first: schema is Field", func() {
			schema.Get("name", "first")
		})
	})

	t.Run("panics when accessing property on non-object in middle", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first (sub): schema is Field", func() {
			schema.Get("name", "first", "sub")
		})
	})

	t.Run("panics when accessing index on non-array at tail", func(t *testing.T) {
		require.PanicsWithError(t, "array is required to access name[0]: schema is Field", func() {
			schema.Get("name", 0)
		})
	})

	t.Run("panics when accessing index on non-array in middle", func(t *testing.T) {
		require.PanicsWithError(t, "array is required to access name[0] (sub): schema is Field", func() {
			schema.Get("name", 0, "sub")
		})
	})

	t.Run("panics on unsupported path type at tail", func(t *testing.T) {
		require.PanicsWithError(t, "unsupported float64 at 1.5: 1.5", func() {
			schema.Get(1.5)
		})
	})

	t.Run("panics on nested unsupported path type in middle", func(t *testing.T) {
		require.PanicsWithError(t, "unsupported float64 at addresses[0].street.1.5 (extra): 1.5", func() {
			schema.Get("addresses", 0, "street", 1.5, "extra")
		})
	})
}
