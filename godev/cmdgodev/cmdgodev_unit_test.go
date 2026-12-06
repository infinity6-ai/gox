package cmdgodev_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/godev/cmdgodev"
	"github.com/infinity6-ai/gox/godev/version"
	"github.com/stretchr/testify/require"
)

func TestUnitCmdGodevPrepare(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		name         string
		expectedName string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		cmd := cmdgodev.Prepare(ctx)
		require.NotNil(t, cmd)
		require.Equal(t, s.expectedName, cmd.Use)
		require.Equal(t, version.Version(), cmd.Version)
		require.NotEmpty(t, cmd.Commands())

		hasVersion := false
		hasGomod := false
		hasGowork := false
		hasGofiles := false
		for _, c := range cmd.Commands() {
			if c.Name() == "version" {
				hasVersion = true
			}
			if c.Name() == "gomod" {
				hasGomod = true
			}
			if c.Name() == "gowork" {
				hasGowork = true
			}
			if c.Name() == "gofiles" {
				hasGofiles = true
			}
		}
		require.True(t, hasVersion)
		require.True(t, hasGomod)
		require.True(t, hasGowork)
		require.True(t, hasGofiles)
	}

	t.Run("Prepare returns root command with version, gomod, gowork, and gofiles subcommands", func(t *testing.T) {
		check(t, testScenario{
			name:         "Prepare returns root command with version, gomod, gowork, and gofiles subcommands",
			expectedName: "godev",
		})
	})
}
