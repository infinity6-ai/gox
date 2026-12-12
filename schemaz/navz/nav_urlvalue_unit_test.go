package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitUrlValue(t *testing.T) {
	num := 10.1
	nums := []float64{20.1, 20.2}
	emptyNums := []float64{}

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
				"empty_nums": {
					UrlValues: func() *schemaz.Parser[[]string] {
						return &schemaz.Parser[[]string]{
							Format: func() ([]string, any) {
								return []string{}, emptyNums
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

	t.Run("returns string and raw value from UrlValue", func(t *testing.T) {
		str, val := navz.UrlValue(schema, "num")
		require.Equal(t, "10.1", str)
		require.Equal(t, 10.1, val)
	})

	t.Run("returns first string and raw value from UrlValues", func(t *testing.T) {
		str, val := navz.UrlValue(schema, "nums")
		require.Equal(t, "20.1", str)
		require.Equal(t, []float64{20.1, 20.2}, val)
	})

	t.Run("returns empty string and raw value from empty UrlValues", func(t *testing.T) {
		str, val := navz.UrlValue(schema, "empty_nums")
		require.Equal(t, "", str)
		require.Equal(t, []float64{}, val)
	})

	t.Run("returns empty string and nil when target is nil", func(t *testing.T) {
		str, val := navz.UrlValue(schema, "missing")
		require.Equal(t, "", str)
		require.Nil(t, val)
	})

	t.Run("panics when target is Field", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at field: schema is Field", func() {
			navz.UrlValue(schema, "field")
		})
	})

	t.Run("panics when target is Object", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at : schema is Object", func() {
			navz.UrlValue(schema)
		})
	})
}
