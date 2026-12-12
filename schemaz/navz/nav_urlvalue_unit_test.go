package navz_test

import (
	"strconv"
	"testing"

	"github.com/infinity6-ai/gox/commonz/strconvz"
	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
	"github.com/stretchr/testify/require"
)

func TestUnitUrlValue(t *testing.T) {
	num := 10.1
	nums := []float64{20.1, 20.2}

	schema := &schemaz.Schema{
		Object: func(read bool) map[string]*schemaz.Schema {
			return map[string]*schemaz.Schema{
				"num": {
					UrlValue: func() *schemaz.Parser[string] {
						return &schemaz.Parser[string]{
							Parse: func(v string) {
								num = strconvz.MustParseNumber[float64](v)
							},
							Format: func() (string, any) {
								return strconv.FormatFloat(num, 'f', -1, 64), num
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

	t.Run("returns string and raw value with GetUrlValue", func(t *testing.T) {
		str, val := navz.GetUrlValue(schema, "num")
		require.Equal(t, "10.1", str)
		require.Equal(t, 10.1, val)
	})

	t.Run("returns empty string and nil when target is nil with GetUrlValue", func(t *testing.T) {
		str, val := navz.GetUrlValue(schema, "missing")
		require.Equal(t, "", str)
		require.Nil(t, val)
	})

	t.Run("updates bound value with SetUrlValue", func(t *testing.T) {
		navz.SetUrlValue(schema, "99.9", "num")
		require.Equal(t, 99.9, num)
		str, val := navz.GetUrlValue(schema, "num")
		require.Equal(t, "99.9", str)
		require.Equal(t, 99.9, val)
	})

	t.Run("panics when target is UrlValues for GetUrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at nums: schema is UrlValues", func() {
			navz.GetUrlValue(schema, "nums")
		})
	})

	t.Run("panics when target is Field for GetUrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "string is required at field: schema is Field", func() {
			navz.GetUrlValue(schema, "field")
		})
	})

	t.Run("panics when target is Field for SetUrlValue", func(t *testing.T) {
		require.PanicsWithError(t, "UrlValue is required at field: schema is Field", func() {
			navz.SetUrlValue(schema, "123", "field")
		})
	})
}
