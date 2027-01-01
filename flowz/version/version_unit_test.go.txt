package version_test

import (
	"testing"

	"github.com/infinity6-ai/gox/flowz/version"
	"github.com/stretchr/testify/require"
)

func TestUnitVersion(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		v := version.Version()
		require.NotEmpty(t, v)
	}

	t.Run("Version returns non-empty version string", func(t *testing.T) {
		check(t, testScenario{
			name: "Version returns non-empty version string",
		})
	})
}
