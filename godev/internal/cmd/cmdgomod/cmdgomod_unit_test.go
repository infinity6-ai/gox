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
		for _, c := range cmd.Commands() {
			if c.Name() == "dep" {
				hasDep = true
			}
		}
		require.True(t, hasDep)
	}

	t.Run("Prepare registers gomod command with dep subcommand", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers gomod command with dep subcommand",
			expectedName: "gomod",
		})
	})
}
