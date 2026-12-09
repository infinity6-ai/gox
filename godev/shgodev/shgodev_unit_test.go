package shgodev_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/procs"
	"github.com/infinity6-ai/gox/godev/shgodev"
	"github.com/infinity6-ai/gox/godev/version"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if procs.Init() {
		return
	}
	os.Exit(m.Run())
}

func TestUnitShgodev_Register(t *testing.T) {
	type testScenario struct {
		name     string
		validate func(t *testing.T)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		s.validate(t)
	}

	t.Run("Proc is registered and retrievable", func(t *testing.T) {
		check(t, testScenario{
			validate: func(t *testing.T) {
				shgodev.Register()
				require.NotNil(t, shgodev.Godev)
				require.Equal(t, "shs/godev/godev.llel", shgodev.Godev.Name)

				p, ok := procs.Get("shs/godev/godev.llel")
				require.True(t, ok)
				require.Equal(t, shgodev.Godev, p)
			},
		})
	})
}

func TestUnitShgodev_Execution(t *testing.T) {
	type testScenario struct {
		args    []string
		wantOut string
		wantErr bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		runner := execllel.New(t.Context(), execllel.Options{
			Stdout: &stdout,
			Stderr: &stderr,
		})
		defer func() { _ = runner.Close() }()

		job := shgodev.Godev.Cmd(runner, s.args...)
		err := job.Wait()

		if s.wantErr {
			require.Error(t, err)
			return
		}
		require.NoError(t, err)
		if s.wantOut != "" {
			require.Contains(t, stdout.String(), s.wantOut)
		}
	}

	t.Run("Version command prints version", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"version"},
			wantOut: version.Version(),
		})
	})

	t.Run("Help flag prints usage", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"--help"},
			wantOut: "godev developer tools",
		})
	})

	t.Run("Subcommand gomod help prints usage", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"gomod", "--help"},
			wantOut: "gomod",
		})
	})

	t.Run("Subcommand gowork help prints usage", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"gowork", "--help"},
			wantOut: "gowork",
		})
	})

	t.Run("Unknown subcommand returns error", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"unknown-subcommand"},
			wantErr: true,
		})
	})
}
