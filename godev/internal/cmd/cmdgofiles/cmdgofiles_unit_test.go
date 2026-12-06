package cmdgofiles_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGofilesPrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		parent := &cobra.Command{Use: "root"}
		cmd := cmdgofiles.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasCheck := false
		for _, c := range cmd.Commands() {
			if c.Name() == "check" {
				hasCheck = true
			}
		}
		require.True(t, hasCheck)
	}

	t.Run("Prepare registers gofiles command with check subcommand", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers gofiles command with check subcommand",
			expectedName: "gofiles",
		})
	})
}
