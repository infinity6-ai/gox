package cmdgowork_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGoworkPrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		parent := &cobra.Command{Use: "root"}
		cmd := cmdgowork.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasGomodReplaces := false
		for _, c := range cmd.Commands() {
			if c.Name() == "gomod-replaces" {
				hasGomodReplaces = true
			}
		}
		require.True(t, hasGomodReplaces)
	}

	t.Run("Prepare registers gowork command with gomod-replaces subcommand", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers gowork command with gomod-replaces subcommand",
			expectedName: "gowork",
		})
	})
}
