package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/stretchr/testify/require"
)

func TestUnitDiscoverComponents(t *testing.T) {
	type testScenario struct {
		name       string
		setup      func(dir string)
		wantComps  []string
		wantDepMap map[string][]string
		wantErr    string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tmpDir := t.TempDir()
		if s.setup != nil {
			s.setup(tmpDir)
		}

		comps, err := DiscoverComponents(tmpDir)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			return
		}

		require.NoError(t, err)
		var names []string
		for _, c := range comps {
			names = append(names, c.Name)
		}
		require.ElementsMatch(t, s.wantComps, names)

		if s.wantDepMap != nil {
			for _, c := range comps {
				if expectedDeps, ok := s.wantDepMap[c.Name]; ok {
					require.Equal(t, expectedDeps, c.Deps)
				}
			}
		}
	}

	t.Run("Empty directory returns known components", func(t *testing.T) {
		check(t, testScenario{
			name:      "empty",
			wantComps: []string{"versionz", "commonz", "godev", "cryptz", "schemaz", "httpz", "routez", "fsz", "msgz", "storez", "bqz", "brwjsz"},
		})
	})

	t.Run("Discovers components and their internal dependencies from go.mod", func(t *testing.T) {
		check(t, testScenario{
			name: "mock components",
			setup: func(dir string) {
				modA := "module github.com/infinity6-ai/gox/modA\n\ngo 1.26\n"
				modB := "module github.com/infinity6-ai/gox/modB\n\ngo 1.26\n\nrequire github.com/infinity6-ai/gox/modA v0.0.1\n"
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "modA"), 0755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "modA", "go.mod"), []byte(modA), 0644))
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "modB"), 0755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "modB", "go.mod"), []byte(modB), 0644))
			},
			wantComps: []string{"modA", "modB"},
			wantDepMap: map[string][]string{
				"modA": nil,
				"modB": {"modA"},
			},
		})
	})

	t.Run("Detects cyclic dependencies in discovered modules", func(t *testing.T) {
		check(t, testScenario{
			name: "cyclic modules",
			setup: func(dir string) {
				modA := "module github.com/infinity6-ai/gox/modA\n\nrequire github.com/infinity6-ai/gox/modB v0.0.1\n"
				modB := "module github.com/infinity6-ai/gox/modB\n\nrequire github.com/infinity6-ai/gox/modA v0.0.1\n"
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "modA"), 0755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "modA", "go.mod"), []byte(modA), 0644))
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "modB"), 0755))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "modB", "go.mod"), []byte(modB), 0644))
			},
			wantErr: "cyclic dependency detected",
		})
	})
}

func TestUnitOrderComponents(t *testing.T) {
	type testScenario struct {
		comps     []Component
		wantOrder []string
		wantErr   string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ordered, err := OrderComponents(s.comps)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			return
		}

		require.NoError(t, err)
		var names []string
		for _, c := range ordered {
			names = append(names, c.Name)
		}
		require.Equal(t, s.wantOrder, names)
	}

	t.Run("Orders linear dependencies correctly", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "c", Deps: []string{"b"}},
				{Name: "b", Deps: []string{"a"}},
				{Name: "a", Deps: nil},
			},
			wantOrder: []string{"a", "b", "c"},
		})
	})

	t.Run("Orders tree dependencies correctly", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "d", Deps: []string{"b", "c"}},
				{Name: "c", Deps: []string{"a"}},
				{Name: "b", Deps: []string{"a"}},
				{Name: "a", Deps: nil},
			},
			wantOrder: []string{"a", "b", "c", "d"},
		})
	})

	t.Run("Detects cyclic dependency between components", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "a", Deps: []string{"b"}},
				{Name: "b", Deps: []string{"a"}},
			},
			wantErr: "cyclic dependency detected",
		})
	})
}

func TestUnitComputeWaves(t *testing.T) {
	type testScenario struct {
		comps     []Component
		wantWaves [][]string
		wantErr   string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		waves, err := ComputeWaves(s.comps)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			return
		}

		require.NoError(t, err)
		var actualWaves [][]string
		for _, w := range waves {
			var waveNames []string
			for _, c := range w {
				waveNames = append(waveNames, c.Name)
			}
			actualWaves = append(actualWaves, waveNames)
		}
		require.Equal(t, s.wantWaves, actualWaves)
	}

	t.Run("Partitions tiers accurately", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "v", Deps: nil},
				{Name: "c", Deps: []string{"v"}},
				{Name: "p1", Deps: []string{"c"}},
				{Name: "p2", Deps: []string{"c"}},
				{Name: "leaf", Deps: []string{"p1", "p2"}},
			},
			wantWaves: [][]string{
				{"v"},
				{"c"},
				{"p1", "p2"},
				{"leaf"},
			},
		})
	})

	t.Run("Fails gracefully on cycle in waves", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "x", Deps: []string{"y"}},
				{Name: "y", Deps: []string{"x"}},
			},
			wantErr: "cyclic dependency detected",
		})
	})
}

func TestUnitBuildHub(t *testing.T) {
	type testScenario struct {
		comps     []Component
		wantErr   string
		testPipes func(t *testing.T, hub *pipellel.Hub)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tmpDir := t.TempDir()
		// Create mock comp.sh
		compSh := filepath.Join(tmpDir, "comp.sh")
		require.NoError(t, os.WriteFile(compSh, []byte("#!/bin/sh\nexit 0\n"), 0755))

		hub, err := BuildHub(tmpDir, s.comps)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			return
		}

		require.NoError(t, err)
		if s.testPipes != nil {
			s.testPipes(t, hub)
		}
	}

	t.Run("Chains lifecycle stages and wires inter-component dependencies", func(t *testing.T) {
		check(t, testScenario{
			comps: []Component{
				{Name: "base", Deps: nil},
				{Name: "app", Deps: []string{"base"}},
			},
			testPipes: func(t *testing.T, hub *pipellel.Hub) {
				// Base component intra-stage chain
				cgBase, ok := hub.Get("codegen:base")
				require.True(t, ok)
				require.Contains(t, cgBase.Deps, "update:base")

				testBase, ok := hub.Get("test:base")
				require.True(t, ok)
				require.Contains(t, testBase.Deps, "codegen:base")

				// App component dependencies
				upApp, ok := hub.Get("update:app")
				require.True(t, ok)
				require.Contains(t, upApp.Deps, "codegen:base")

				testApp, ok := hub.Get("test:app")
				require.True(t, ok)
				require.Contains(t, testApp.Deps, "codegen:app")
				require.Contains(t, testApp.Deps, "test:base")

				// Top-level composite meta-pipes
				compTest, ok := hub.Get("test")
				require.True(t, ok)
				require.Contains(t, compTest.Deps, "test:base")
				require.Contains(t, compTest.Deps, "test:app")

				compCodegen, ok := hub.Get("codegen")
				require.True(t, ok)
				require.Contains(t, compCodegen.Deps, "codegen:base")
				require.Contains(t, compCodegen.Deps, "codegen:app")
			},
		})
	})

	t.Run("Returns error when comp.sh does not exist", func(t *testing.T) {
		emptyDir := t.TempDir()
		_, err := BuildHub(emptyDir, []Component{{Name: "x"}})
		require.Error(t, err)
		require.Contains(t, err.Error(), "comp.sh not found")
	})
}

func TestUnitPipellelcmd_Buildllel(t *testing.T) {
	type testScenario struct {
		args    []string
		wantOut string
		wantErr bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tmpDir := t.TempDir()
		compSh := filepath.Join(tmpDir, "comp.sh")
		require.NoError(t, os.WriteFile(compSh, []byte("#!/bin/sh\nexit 0\n"), 0755))

		comps := []Component{
			{Name: "v", Deps: nil},
			{Name: "c", Deps: []string{"v"}},
		}

		hub, err := BuildHub(tmpDir, comps)
		require.NoError(t, err)

		rootCmd := pipellelcmd.New(hub, pipellelcmd.Options{
			Use: "buildllel",
		})
		var buf bytes.Buffer
		rootCmd.SetOut(&buf)
		rootCmd.SetErr(&buf)
		rootCmd.SetArgs(s.args)

		err = rootCmd.Execute()
		if s.wantErr {
			require.Error(t, err)
		} else {
			require.NoError(t, err)
		}

		if s.wantOut != "" {
			require.Contains(t, buf.String(), s.wantOut)
		}
	}

	t.Run("Root command help output contains comp group and workspace commands", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"--help"},
			wantOut: "comp",
		})
	})

	t.Run("Comp subgroup help output lists components", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"comp", "--help"},
			wantOut: "Component lifecycle tasks",
		})
	})

	t.Run("Comp component subgroup contains lifecycle tasks", func(t *testing.T) {
		check(t, testScenario{
			args:    []string{"comp", "c", "--help"},
			wantOut: "Tasks for c",
		})
	})

	t.Run("Executes nested component task comp c test", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"comp", "c", "test"},
		})
	})

	t.Run("Executes nested component task comp c codegen", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"comp", "c", "codegen"},
		})
	})
}
