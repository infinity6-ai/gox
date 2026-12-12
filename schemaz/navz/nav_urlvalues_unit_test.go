package navz_test

import (
	"strconv"
	"testing"

	"github.com/infinity6-ai/gox/commonz/strconvz"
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
							Parse: func(v []string) {
								nums = make([]float64, len(v))
								for i, s := range v {
									nums[i] = strconvz.MustParseNumber[float64](s)
								}
							},
							Format: func() ([]string, any) {
								out := make([]string, len(nums))
								for i, n := range nums {
									out[i] = strconv.FormatFloat(n, 'f', -1, 64)
								}
								return out, nums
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

	t.Run("returns string slice and raw slice with GetUrlValues", func(t *testing.T) {
		strs, val := navz.GetUrlValues(schema, "nums")
		require.Equal(t, []string{"20.1", "20.2"}, strs)
		require.Equal(t, []float64{20.1, 20.2}, val)
	})

	t.Run("returns nil, nil when target is nil with GetUrlValues", func(t *testing.T) {
		strs, val := navz.GetUrlValues(schema, "missing")
		require.Nil(t, strs)
		require.Nil(t, val)
	})

	t.Run("replaces from offset 0 with SetUrlValues", func(t *testing.T) {
		navz.SetUrlValues(schema, 0, []string{"100.1", "200.2"}, "nums")
		require.Equal(t, []float64{100.1, 200.2}, nums)
	})

	t.Run("appends with offset -1 with SetUrlValues", func(t *testing.T) {
		navz.SetUrlValues(schema, -1, []string{"300.3"}, "nums")
		require.Equal(t, []float64{100.1, 200.2, 300.3}, nums)
	})

	t.Run("updates at offset 1 with SetUrlValues", func(t *testing.T) {
		navz.SetUrlValues(schema, 1, []string{"999.9"}, "nums")
		require.Equal(t, []float64{100.1, 999.9, 300.3}, nums)
	})

	t.Run("panics when target is UrlValue for GetUrlValues", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at num: schema is UrlValue", func() {
			navz.GetUrlValues(schema, "num")
		})
	})

	t.Run("panics when target is Field for GetUrlValues", func(t *testing.T) {
		require.PanicsWithError(t, "[]string is required at field: schema is Field", func() {
			navz.GetUrlValues(schema, "field")
		})
	})

	t.Run("panics when target is Field for SetUrlValues", func(t *testing.T) {
		require.PanicsWithError(t, "UrlValues is required at field: schema is Field", func() {
			navz.SetUrlValues(schema, 0, []string{"1"}, "field")
		})
	})
}
