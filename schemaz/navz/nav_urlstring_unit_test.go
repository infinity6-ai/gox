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

	t.Run("returns string from UrlValue", func(t *testing.T) {
		str := navz.UrlString(schema, "num")
		require.Equal(t, "10.1", str)
	})

	t.Run("returns first string from UrlValues", func(t *testing.T) {
		str := navz.UrlString(schema, "nums")
		require.Equal(t, "20.1", str)
	})

	t.Run("returns empty string from empty UrlValues", func(t *testing.T) {
		str := navz.UrlString(schema, "empty_nums")
		require.Equal(t, "", str)
	})

	t.Run("returns empty string when target is nil", func(t *testing.T) {
		str := navz.UrlString(schema, "missing")
		require.Equal(t, "", str)
	})

	t.Run("panics when target is Field", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at field: schema is Field", func() {
			navz.UrlString(schema, "field")
		})
	})
}
