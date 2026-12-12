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

func TestUnitSchemaNav(t *testing.T) {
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
		target := schema.Nav("addresses", 0, "street")
		require.NotNil(t, target)
		require.Equal(t, "Field", target.Type())
	})

	t.Run("returns nil on non-existent object key", func(t *testing.T) {
		target := schema.Nav("missing")
		require.Nil(t, target)
	})

	t.Run("returns nil on out of bounds array index", func(t *testing.T) {
		target := schema.Nav("addresses", 5, "street")
		require.Nil(t, target)
	})

	t.Run("returns nil on negative array index", func(t *testing.T) {
		target := schema.Nav("addresses", -1, "street")
		require.Nil(t, target)
	})

	t.Run("panics when accessing property on non-object at tail", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first: schema is Field", func() {
			schema.Nav("name", "first")
		})
	})

	t.Run("panics when accessing property on non-object in middle", func(t *testing.T) {
		require.PanicsWithError(t, "object is required to access name.first (sub): schema is Field", func() {
			schema.Nav("name", "first", "sub")
		})
	})

	t.Run("panics when accessing index on non-array at tail", func(t *testing.T) {
		require.PanicsWithError(t, "array is required to access name[0]: schema is Field", func() {
			schema.Nav("name", 0)
		})
	})

	t.Run("panics when accessing index on non-array in middle", func(t *testing.T) {
		require.PanicsWithError(t, "array is required to access name[0] (sub): schema is Field", func() {
			schema.Nav("name", 0, "sub")
		})
	})

	t.Run("panics on unsupported path type at tail", func(t *testing.T) {
		require.PanicsWithError(t, "unsupported float64 at 1.5: 1.5", func() {
			schema.Nav(1.5)
		})
	})

	t.Run("panics on nested unsupported path type in middle", func(t *testing.T) {
		require.PanicsWithError(t, "unsupported float64 at addresses[0].street.1.5 (extra): 1.5", func() {
			schema.Nav("addresses", 0, "street", 1.5, "extra")
		})
	})
}

func TestUnitSchemaNavAny(t *testing.T) {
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
		val := schema.NavAny("name")
		require.Equal(t, &user.Name, val)
	})

	t.Run("returns nil when target is nil", func(t *testing.T) {
		val := schema.NavAny("non_existent")
		require.Nil(t, val)
	})

	t.Run("panics when target is Object", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at : schema is Object", func() {
			schema.NavAny()
		})
	})

	t.Run("panics when target is Array", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at items: schema is Array", func() {
			schema.NavAny("items")
		})
	})

	t.Run("panics when target is UrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_val: schema is UrlValue", func() {
			schema.NavAny("url_val")
		})
	})

	t.Run("panics when target is UrlValues", func(t *testing.T) {
		require.PanicsWithError(t, "value is required at url_vals: schema is UrlValues", func() {
			schema.NavAny("url_vals")
		})
	})
}

func TestUnitSchemaNavStrings(t *testing.T) {
	name := "Alice"
	var nilStr *string
	tags := []string{"red", "blue"}
	var nilTags *[]string
	age := 30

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
				"name_ptr": {
					Field: func() any { return &name },
				},
				"name_val": {
					Field: func() any { return name },
				},
				"nil_str": {
					Field: func() any { return nilStr },
				},
				"tags_ptr": {
					Field: func() any { return &tags },
				},
				"tags_val": {
					Field: func() any { return tags },
				},
				"nil_tags": {
					Field: func() any { return nilTags },
				},
				"age": {
					Field: func() any { return &age },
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
		got := schema.NavStrings("url_vals")
		require.Equal(t, []string{"v1", "v2"}, got)
	})

	t.Run("wraps single string from UrlValue into slice", func(t *testing.T) {
		got := schema.NavStrings("url_val")
		require.Equal(t, []string{"hello"}, got)
	})

	t.Run("returns slice from *[]string Field", func(t *testing.T) {
		got := schema.NavStrings("tags_ptr")
		require.Equal(t, []string{"red", "blue"}, got)
	})

	t.Run("returns slice from []string Field", func(t *testing.T) {
		got := schema.NavStrings("tags_val")
		require.Equal(t, []string{"red", "blue"}, got)
	})

	t.Run("wraps single *string Field into slice", func(t *testing.T) {
		got := schema.NavStrings("name_ptr")
		require.Equal(t, []string{"Alice"}, got)
	})

	t.Run("wraps single string Field into slice", func(t *testing.T) {
		got := schema.NavStrings("name_val")
		require.Equal(t, []string{"Alice"}, got)
	})

	t.Run("returns nil for nil *string and nil *[]string Fields", func(t *testing.T) {
		require.Nil(t, schema.NavStrings("nil_str"))
		require.Nil(t, schema.NavStrings("nil_tags"))
	})

	t.Run("returns nil when target is nil", func(t *testing.T) {
		require.Nil(t, schema.NavStrings("missing"))
	})

	t.Run("panics when Field is not string or []string", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at age: value is *int", func() {
			schema.NavStrings("age")
		})
	})

	t.Run("panics when target is Object", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at : schema is Object", func() {
			schema.NavStrings()
		})
	})

	t.Run("panics when target is Array", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at items: schema is Array", func() {
			schema.NavStrings("items")
		})
	})
}
