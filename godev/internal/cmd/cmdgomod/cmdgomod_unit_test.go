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

		hasDep := false
		hasReplace := false
		hasCheck := false
		for _, c := range cmd.Commands() {
			if c.Name() == "dep" {
				hasDep = true
			}
			if c.Name() == "replace" {
				hasReplace = true
			}
			if c.Name() == "check" {
				hasCheck = true
			}
		}
		require.True(t, hasDep)
		require.True(t, hasReplace)
		require.True(t, hasCheck)
	}

	t.Run("Prepare registers gomod command with dep, replace, and check subcommands", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers gomod command with dep, replace, and check subcommands",
			expectedName: "gomod",
		})
	})
}
