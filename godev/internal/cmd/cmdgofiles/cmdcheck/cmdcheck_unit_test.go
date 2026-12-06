package cmdcheck_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgofiles/cmdcheck"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdCheckPrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		parent := &cobra.Command{Use: "gofiles"}
		cmd := cmdcheck.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasCyclicImports := false
		for _, c := range cmd.Commands() {
			if c.Name() == "cyclic-imports" {
				hasCyclicImports = true
			}
		}
		require.True(t, hasCyclicImports)
	}

	t.Run("Prepare registers check command with cyclic-imports subcommand", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers check command with cyclic-imports subcommand",
			expectedName: "check",
		})
	})
}
