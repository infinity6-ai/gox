package godevgomod_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/modfile"
)

func TestUnitDepSetVersion_Execute(t *testing.T) {
	type testScenario struct {
		name          string
		initialGomod  string
		prefix        string
		targetVersion string
		customGomod   func(dir string) string
		cancelContext bool
		nilInstance   bool
		expectedErr   string
		validate      func(t *testing.T, gomodPath string, content string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		if s.cancelContext {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}

		tmpDir := t.TempDir()
		var gomodPath string
		if s.customGomod != nil {
			gomodPath = s.customGomod(tmpDir)
		} else if s.initialGomod != "" {
			gomodPath = filepath.Join(tmpDir, "go.mod")
			err := os.WriteFile(gomodPath, []byte(s.initialGomod), 0o644)
			require.NoError(t, err)
		}

		var runner *godevgomod.DepSetVersion
		if !s.nilInstance {
			runner = godevgomod.NewDepSetVersion(gomodPath, s.prefix, s.targetVersion)
		}

		err := runner.Execute(ctx)
		if s.expectedErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}

		require.NoError(t, err)
		if s.validate != nil {
			readPath := gomodPath
			if readPath == "" {
				readPath = "go.mod"
			}
			updatedContent, err := os.ReadFile(readPath)
			require.NoError(t, err)
			s.validate(t, readPath, string(updatedContent))
		}
	}

	t.Run("Updates multiple matching requirements and preserves non-matching", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/versionz v0.0.90
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
)
`
		check(t, testScenario{
			name:          "Updates multiple matching requirements and preserves non-matching",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.91",
			validate: func(t *testing.T, gomodPath string, content string) {
				f, err := modfile.Parse(gomodPath, []byte(content), nil)
				require.NoError(t, err)
				foundCommonz := false
				foundVersionz := false
				foundCobra := false
				for _, req := range f.Require {
					switch req.Mod.Path {
					case "github.com/infinity6-ai/gox/commonz":
						foundCommonz = true
						require.Equal(t, "v0.0.91", req.Mod.Version)
					case "github.com/infinity6-ai/gox/versionz":
						foundVersionz = true
						require.Equal(t, "v0.0.91", req.Mod.Version)
					case "github.com/spf13/cobra":
						foundCobra = true
						require.Equal(t, "v1.10.2", req.Mod.Version)
					}
				}
				require.True(t, foundCommonz)
				require.True(t, foundVersionz)
				require.True(t, foundCobra)
			},
		})
	})

	t.Run("Preserves comments and indirect annotations", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/indirectpkg v0.0.90 // indirect
)
`
		check(t, testScenario{
			name:          "Preserves comments and indirect annotations",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox/",
			targetVersion: "v0.0.95",
			validate: func(t *testing.T, gomodPath string, content string) {
				require.Contains(t, content, "github.com/infinity6-ai/gox/indirectpkg v0.0.95 // indirect")
			},
		})
	})

	t.Run("Normalizes target version without v prefix", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require github.com/infinity6-ai/gox/commonz v0.0.1
`
		check(t, testScenario{
			name:          "Normalizes target version without v prefix",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "1.2.3",
			validate: func(t *testing.T, gomodPath string, content string) {
				f, err := modfile.Parse(gomodPath, []byte(content), nil)
				require.NoError(t, err)
				require.Len(t, f.Require, 1)
				require.Equal(t, "v1.2.3", f.Require[0].Mod.Version)
			},
		})
	})

	t.Run("Prefix does not match similar module prefix without boundary", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox-other/pkg v0.0.90
)
`
		check(t, testScenario{
			name:          "Prefix does not match similar module prefix without boundary",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, gomodPath string, content string) {
				f, err := modfile.Parse(gomodPath, []byte(content), nil)
				require.NoError(t, err)
				for _, req := range f.Require {
					if req.Mod.Path == "github.com/infinity6-ai/gox/commonz" {
						require.Equal(t, "v0.0.99", req.Mod.Version)
					}
					if req.Mod.Path == "github.com/infinity6-ai/gox-other/pkg" {
						require.Equal(t, "v0.0.90", req.Mod.Version)
					}
				}
			},
		})
	})

	t.Run("Updates versioned replace directives matching prefix", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require github.com/infinity6-ai/gox/commonz v0.0.90

replace github.com/infinity6-ai/gox/commonz => github.com/infinity6-ai/gox/commonz v0.0.90
replace github.com/infinity6-ai/gox/fsz => ../fsz
`
		check(t, testScenario{
			name:          "Updates versioned replace directives matching prefix",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, gomodPath string, content string) {
				f, err := modfile.Parse(gomodPath, []byte(content), nil)
				require.NoError(t, err)
				require.Equal(t, "v0.0.99", f.Require[0].Mod.Version)

				for _, rep := range f.Replace {
					if rep.Old.Path == "github.com/infinity6-ai/gox/commonz" {
						require.Equal(t, "v0.0.99", rep.New.Version)
					}
					if rep.Old.Path == "github.com/infinity6-ai/gox/fsz" {
						require.Equal(t, "", rep.New.Version)
						require.Equal(t, "../fsz", rep.New.Path)
					}
				}
			},
		})
	})

	t.Run("Leaves file untouched when no dependencies match prefix", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/versionz

go 1.26.1

require (
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
)
`
		check(t, testScenario{
			name:          "Leaves file untouched when no dependencies match prefix",
			initialGomod:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, gomodPath string, content string) {
				f, err := modfile.Parse(gomodPath, []byte(content), nil)
				require.NoError(t, err)
				require.Len(t, f.Require, 2)
				require.Equal(t, "v1.10.2", f.Require[0].Mod.Version)
				require.Equal(t, "v1.12.1", f.Require[1].Mod.Version)
			},
		})
	})

	t.Run("Defaults to go.mod in working directory when Gomod is empty", func(t *testing.T) {
		initial := `module sample

go 1.26.1

require github.com/infinity6-ai/gox/commonz v0.0.1
`
		check(t, testScenario{
			name: "Defaults to go.mod in working directory when Gomod is empty",
			customGomod: func(dir string) string {
				cwd, err := os.Getwd()
				require.NoError(t, err)
				err = os.Chdir(dir)
				require.NoError(t, err)
				t.Cleanup(func() {
					_ = os.Chdir(cwd)
				})
				err = os.WriteFile("go.mod", []byte(initial), 0o644)
				require.NoError(t, err)
				return ""
			},
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, gomodPath string, content string) {
				localContent, err := os.ReadFile("go.mod")
				require.NoError(t, err)
				require.Contains(t, string(localContent), "v0.0.99")
			},
		})
	})

	t.Run("Returns error when prefix is empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when prefix is empty",
			initialGomod:  "module test\n\ngo 1.26.1\n",
			prefix:        "",
			targetVersion: "v0.0.99",
			expectedErr:   "prefix is required",
		})
	})

	t.Run("Returns error when target version is empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when target version is empty",
			initialGomod:  "module test\n\ngo 1.26.1\n",
			prefix:        "github.com/foo",
			targetVersion: "",
			expectedErr:   "target version is required",
		})
	})

	t.Run("Returns error when go.mod file does not exist", func(t *testing.T) {
		check(t, testScenario{
			name: "Returns error when go.mod file does not exist",
			customGomod: func(dir string) string {
				return filepath.Join(dir, "nonexistent", "go.mod")
			},
			prefix:        "github.com/foo",
			targetVersion: "v1.0.0",
			expectedErr:   "failed to read go.mod file",
		})
	})

	t.Run("Returns error when go.mod file has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when go.mod file has invalid syntax",
			initialGomod:  "this is not valid go mod syntax {{{{",
			prefix:        "github.com/foo",
			targetVersion: "v1.0.0",
			expectedErr:   "failed to parse go.mod file",
		})
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when context is canceled",
			initialGomod:  "module test\n\ngo 1.26.1\n",
			prefix:        "github.com/foo",
			targetVersion: "v1.0.0",
			cancelContext: true,
			expectedErr:   "context canceled",
		})
	})

	t.Run("Returns error when DepSetVersion instance is nil", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when DepSetVersion instance is nil",
			nilInstance:   true,
			prefix:        "github.com/foo",
			targetVersion: "v1.0.0",
			expectedErr:   "DepSetVersion instance cannot be nil",
		})
	})
}
