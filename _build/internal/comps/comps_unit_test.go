package comps_test

import . "github.com/infinity6-ai/gox/_build/internal/comps"

import (
	"os"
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

func TestUnitCompsRegistry(t *testing.T) {
	type testScenario struct {
		name     string
		compName string
		wantFind bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		c, found := Find(s.compName)
		require.Equal(t, s.wantFind, found)
		if s.wantFind {
			require.Equal(t, s.compName, c.Name)
			require.NotPanics(t, func() {
				got := MustFind(s.compName)
				require.Equal(t, s.compName, got.Name)
			})
		} else {
			require.Panics(t, func() {
				MustFind(s.compName)
			})
		}
	}

	all := All()
	require.Len(t, all, 13, "expected 13 components")

	names := Names()
	require.Len(t, names, 13)
	require.Equal(t, "versionz", names[0])
	require.Equal(t, "commonz", names[1])
	require.Equal(t, "brwjsz", names[11])
	require.Equal(t, "flowz", names[12])

	t.Run("Finds versionz component", func(t *testing.T) {
		check(t, testScenario{
			name:     "Finds versionz component",
			compName: "versionz",
			wantFind: true,
		})
	})

	t.Run("Finds commonz component", func(t *testing.T) {
		check(t, testScenario{
			name:     "Finds commonz component",
			compName: "commonz",
			wantFind: true,
		})
	})

	t.Run("Returns false and panics for unknown component", func(t *testing.T) {
		check(t, testScenario{
			name:     "Returns false and panics for unknown component",
			compName: "unknown-comp-xyz",
			wantFind: false,
		})
	})
}

func TestUnitCompsHasTestScript(t *testing.T) {
	root := repoRoot(t)

	type testScenario struct {
		name      string
		compName  string
		wantExist bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := HasTestScript(root, s.compName)
		require.Equal(t, s.wantExist, got)
	}

	t.Run("cryptz has cmd_unit_test.sh", func(t *testing.T) {
		check(t, testScenario{
			name:      "cryptz has cmd_unit_test.sh",
			compName:  "cryptz",
			wantExist: true,
		})
	})

	t.Run("brwjsz has cmd_unit_test.sh", func(t *testing.T) {
		check(t, testScenario{
			name:      "brwjsz has cmd_unit_test.sh",
			compName:  "brwjsz",
			wantExist: true,
		})
	})

	t.Run("versionz does not have cmd_unit_test.sh", func(t *testing.T) {
		check(t, testScenario{
			name:      "versionz does not have cmd_unit_test.sh",
			compName:  "versionz",
			wantExist: false,
		})
	})
}

func TestUnitCompsHasBenchmark(t *testing.T) {
	root := repoRoot(t)

	type testScenario struct {
		name      string
		compName  string
		wantExist bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		got := HasBenchmark(root, s.compName)
		require.Equal(t, s.wantExist, got)
	}

	t.Run("flowz has Dockerfile.benchmark", func(t *testing.T) {
		check(t, testScenario{
			name:      "flowz has Dockerfile.benchmark",
			compName:  "flowz",
			wantExist: true,
		})
	})

	t.Run("commonz does not have Dockerfile.benchmark", func(t *testing.T) {
		check(t, testScenario{
			name:      "commonz does not have Dockerfile.benchmark",
			compName:  "commonz",
			wantExist: false,
		})
	})
}

func TestUnitCompsValidateGraph(t *testing.T) {
	type testScenario struct {
		name    string
		comps   []Comp
		wantErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		err := ValidateGraph(s.comps)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("Default registry is a valid acyclic graph", func(t *testing.T) {
		check(t, testScenario{
			name:  "Default registry is a valid acyclic graph",
			comps: All(),
		})
	})

	t.Run("Detects duplicate component names", func(t *testing.T) {
		check(t, testScenario{
			name: "Detects duplicate component names",
			comps: []Comp{
				{Name: "a"},
				{Name: "a"},
			},
			wantErr: "duplicate component name",
		})
	})

	t.Run("Detects unknown dependencies", func(t *testing.T) {
		check(t, testScenario{
			name: "Detects unknown dependencies",
			comps: []Comp{
				{Name: "a", Deps: []string{"b"}},
			},
			wantErr: "unknown dependency",
		})
	})

	t.Run("Detects direct circular dependency", func(t *testing.T) {
		check(t, testScenario{
			name: "Detects direct circular dependency",
			comps: []Comp{
				{Name: "a", Deps: []string{"b"}},
				{Name: "b", Deps: []string{"a"}},
			},
			wantErr: "circular dependency detected",
		})
	})

	t.Run("Detects indirect circular dependency", func(t *testing.T) {
		check(t, testScenario{
			name: "Detects indirect circular dependency",
			comps: []Comp{
				{Name: "a", Deps: []string{"b"}},
				{Name: "b", Deps: []string{"c"}},
				{Name: "c", Deps: []string{"a"}},
			},
			wantErr: "circular dependency detected",
		})
	})
}

func TestUnitCompsValidateDirs(t *testing.T) {
	root := repoRoot(t)

	type testScenario struct {
		name    string
		repoDir string
		comps   []Comp
		wantErr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		err := ValidateDirs(s.repoDir, s.comps)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
		} else {
			require.NoError(t, err)
		}
	}

	t.Run("Validates all 13 components exist on disk with go.mod", func(t *testing.T) {
		check(t, testScenario{
			name:    "Validates all 13 components exist on disk with go.mod",
			repoDir: root,
			comps:   All(),
		})
	})

	t.Run("Fails when directory is missing", func(t *testing.T) {
		tmpDir := t.TempDir()
		check(t, testScenario{
			name:    "Fails when directory is missing",
			repoDir: tmpDir,
			comps:   []Comp{{Name: "nonexistent"}},
			wantErr: "component directory missing",
		})
	})

	t.Run("Fails when go.mod is missing", func(t *testing.T) {
		tmpDir := t.TempDir()
		compDir := filepath.Join(tmpDir, "mycomp")
		require.NoError(t, os.MkdirAll(compDir, 0755))
		check(t, testScenario{
			name:    "Fails when go.mod is missing",
			repoDir: tmpDir,
			comps:   []Comp{{Name: "mycomp"}},
			wantErr: "missing go.mod",
		})
	})
}

func TestUnitCompsMustValidate(t *testing.T) {
	root := repoRoot(t)
	require.NotPanics(t, func() {
		MustValidate(root)
	})
}
