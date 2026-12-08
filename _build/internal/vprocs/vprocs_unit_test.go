package vprocs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitVprocsRegistration(t *testing.T) {
	require.NotPanics(t, func() {
		Register()
	})
	require.NotNil(t, CleanProc)
	require.Equal(t, "clean.llel", CleanProc.Name())
}

func TestUnitVprocsClean(t *testing.T) {
	type testScenario struct {
		name       string
		compNames  []string
		wantGone   []string
		wantRemain []string
	}

	setupDir := func(t *testing.T) string {
		t.Helper()
		tmpDir := t.TempDir()

		// Create directories
		dirs := []string{
			filepath.Join(tmpDir, "target"),
			filepath.Join(tmpDir, "bin"),
			filepath.Join(tmpDir, "commonz", "target"),
			filepath.Join(tmpDir, "commonz", "bin"),
			filepath.Join(tmpDir, "commonz", "nested", "sub", "target"),
			filepath.Join(tmpDir, "cryptz", "target"),
			filepath.Join(tmpDir, "cryptz", "bin"),
		}
		for _, d := range dirs {
			require.NoError(t, os.MkdirAll(d, 0755))
			require.NoError(t, os.WriteFile(filepath.Join(d, "file.txt"), []byte("artifact"), 0644))
		}
		return tmpDir
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tmpDir := setupDir(t)

		Clean(tmpDir, s.compNames...)

		for _, gone := range s.wantGone {
			fullPath := filepath.Join(tmpDir, gone)
			_, err := os.Stat(fullPath)
			require.True(t, os.IsNotExist(err), "expected %s to be removed", gone)
		}
		for _, remain := range s.wantRemain {
			fullPath := filepath.Join(tmpDir, remain)
			_, err := os.Stat(fullPath)
			require.NoError(t, err, "expected %s to remain", remain)
		}
	}

	t.Run("Clean single component removes only that component target directories recursively and preserves bin", func(t *testing.T) {
		check(t, testScenario{
			name:      "Clean single component removes only that component target directories recursively and preserves bin",
			compNames: []string{"commonz"},
			wantGone: []string{
				filepath.Join("commonz", "target"),
				filepath.Join("commonz", "nested", "sub", "target"),
			},
			wantRemain: []string{
				"target",
				"bin",
				filepath.Join("commonz", "bin"),
				filepath.Join("cryptz", "target"),
				filepath.Join("cryptz", "bin"),
			},
		})
	})

	t.Run("Clean all removes all target directories anywhere but preserves bin directories", func(t *testing.T) {
		check(t, testScenario{
			name:      "Clean all removes all target directories anywhere but preserves bin directories",
			compNames: []string{"all"},
			wantGone: []string{
				"target",
				filepath.Join("commonz", "target"),
				filepath.Join("commonz", "nested", "sub", "target"),
				filepath.Join("cryptz", "target"),
			},
			wantRemain: []string{
				"bin",
				filepath.Join("commonz", "bin"),
				filepath.Join("cryptz", "bin"),
			},
		})
	})
}
