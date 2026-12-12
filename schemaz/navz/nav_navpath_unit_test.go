package navz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/schemaz/navz"
	"github.com/stretchr/testify/require"
)

func TestUnitFormatPath(t *testing.T) {
	type testScenario struct {
		path []any
		want string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := navz.FormatPath(s.path...)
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
