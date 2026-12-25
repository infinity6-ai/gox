package versioninc_test

import . "github.com/infinity6-ai/gox/_build/internal/versioninc"

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitVersionincNext(t *testing.T) {
	type testScenario struct {
		current string
		want    string
		wantErr bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got, err := Next(s.current)
		if s.wantErr {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
			require.Equal(t, s.want, got)
		}
	}

	t.Run("Increments v0.0.94 to v0.0.95", func(t *testing.T) {
		check(t, testScenario{
			current: "v0.0.94",
			want:    "v0.0.95",
		})
	})

	t.Run("Increments v0.0.9 to v0.0.10", func(t *testing.T) {
		check(t, testScenario{
			current: "v0.0.9",
			want:    "v0.0.10",
		})
	})

	t.Run("Increments 1.2.3 to 1.2.4", func(t *testing.T) {
		check(t, testScenario{
			current: "1.2.3",
			want:    "1.2.4",
		})
	})

	t.Run("Fails on non-numeric version", func(t *testing.T) {
		check(t, testScenario{
			current: "abc",
			wantErr: true,
		})
	})
}

func TestUnitVersionincIncrementFile(t *testing.T) {
	tmpDir := t.TempDir()
	filePath := filepath.Join(tmpDir, "version.go")

	initialContent := "package version\n\nfunc Version() string {\n\treturn \"v0.0.94\"\n}\n"
	require.NoError(t, os.WriteFile(filePath, []byte(initialContent), 0644))

	newVer, err := IncrementFile(filePath)
	require.NoError(t, err)
	require.Equal(t, "v0.0.95", newVer)

	content, err := os.ReadFile(filePath)
	require.NoError(t, err)
	require.Contains(t, string(content), `return "v0.0.95"`)
}
