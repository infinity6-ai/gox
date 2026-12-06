package cmdgomod_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGomodPrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		parent := &cobra.Command{Use: "root"}
		cmd := cmdgomod.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasSetVersion := false
		hasGetUniqueVersions := false
		for _, c := range cmd.Commands() {
			if c.Name() == "set-version" {
				hasSetVersion = true
			}
			if c.Name() == "get-unique-versions" {
				hasGetUniqueVersions = true
			}
		}
		require.True(t, hasSetVersion)
		require.True(t, hasGetUniqueVersions)
	}

	t.Run("Prepare registers gomod command with set-version and get-unique-versions subcommands", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers gomod command with set-version and get-unique-versions subcommands",
			expectedName: "gomod",
		})
	})
}
