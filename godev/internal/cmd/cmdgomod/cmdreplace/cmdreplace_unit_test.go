package cmdreplace_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgomod/cmdreplace"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdReplacePrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		parent := &cobra.Command{Use: "gomod"}
		cmd := cmdreplace.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasMonoRepo := false
		for _, c := range cmd.Commands() {
			if c.Name() == "mono-repo" {
				hasMonoRepo = true
			}
		}
		require.True(t, hasMonoRepo)
	}

	t.Run("Prepare registers replace command with mono-repo subcommand", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers replace command with mono-repo subcommand",
			expectedName: "replace",
		})
	})
}
