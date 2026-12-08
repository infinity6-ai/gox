package release

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// repoRoot resolves the repository root relative to this test file.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	return root
}

func TestUnitReleaseTagExists(t *testing.T) {
	root := repoRoot(t)

	type testScenario struct {
		name       string
		tag        string
		wantExists bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := TagExists(root, s.tag)
		require.Equal(t, s.wantExists, got)
	}

	t.Run("Existing tag v0.0.94 returns true", func(t *testing.T) {
		check(t, testScenario{
			name:       "Existing tag v0.0.94 returns true",
			tag:        "v0.0.94",
			wantExists: true,
		})
	})

	t.Run("Nonexistent tag returns false", func(t *testing.T) {
		check(t, testScenario{
			name:       "Nonexistent tag returns false",
			tag:        "v999.999.999-never-exists",
			wantExists: false,
		})
	})

	t.Run("Empty tag returns false", func(t *testing.T) {
		check(t, testScenario{
			name:       "Empty tag returns false",
			tag:        "",
			wantExists: false,
		})
	})
}

func TestUnitReleaseCheckTagExists(t *testing.T) {
	root := repoRoot(t)

	type testScenario struct {
		name    string
		tag     string
		notFlag bool
		wantErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		err := CheckTagExists(root, s.tag, s.notFlag)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			require.Panics(t, func() {
				MustCheckTagExists(root, s.tag, s.notFlag)
			})
		} else {
			require.NoError(t, err)
			require.NotPanics(t, func() {
				MustCheckTagExists(root, s.tag, s.notFlag)
			})
		}
	}

	t.Run("Existing tag without not flag succeeds", func(t *testing.T) {
		check(t, testScenario{
			name:    "Existing tag without not flag succeeds",
			tag:     "v0.0.94",
			notFlag: false,
		})
	})

	t.Run("Existing tag with not flag fails", func(t *testing.T) {
		check(t, testScenario{
			name:    "Existing tag with not flag fails",
			tag:     "v0.0.94",
			notFlag: true,
			wantErr: "already exists (expected NOT to exist)",
		})
	})

	t.Run("Nonexistent tag without not flag fails", func(t *testing.T) {
		check(t, testScenario{
			name:    "Nonexistent tag without not flag fails",
			tag:     "v999.999.999-never-exists",
			notFlag: false,
			wantErr: "does not exist",
		})
	})

	t.Run("Nonexistent tag with not flag succeeds", func(t *testing.T) {
		check(t, testScenario{
			name:    "Nonexistent tag with not flag succeeds",
			tag:     "v999.999.999-never-exists",
			notFlag: true,
		})
	})
}
