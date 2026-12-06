package cmdcheck_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/internal/cmd/cmdgowork/cmdcheck"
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
		parent := &cobra.Command{Use: "gowork"}
		cmd := cmdcheck.Prepare(ctx, parent)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)

		hasGomodNoReplaces := false
		hasCyclic := false
		hasCyclicImports := false
		for _, c := range cmd.Commands() {
			if c.Name() == "gomod-no-replaces" {
				hasGomodNoReplaces = true
			}
			if c.Name() == "cyclic" {
				hasCyclic = true
			}
			if c.Name() == "cyclic-imports" {
				hasCyclicImports = true
			}
		}
		require.True(t, hasGomodNoReplaces)
		require.True(t, hasCyclic)
		require.True(t, hasCyclicImports)
	}

	t.Run("Prepare registers check command with all subcommands", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare registers check command with all subcommands",
			expectedName: "check",
		})
	})
}
