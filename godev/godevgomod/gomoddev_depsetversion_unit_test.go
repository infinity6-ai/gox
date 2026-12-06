package godevgomod_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
	"golang.org/x/mod/modfile"
)

func TestUnitDepSetVersion_Execute(t *testing.T) {
	type testScenario struct {
		name          string
		inputContent  string
		prefix        string
		targetVersion string
		cancelContext bool
		nilInstance   bool
		expectedErr   string
		validate      func(t *testing.T, output string)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		if s.cancelContext {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}

		var runner *godevgomod.DepSetVersion
		if !s.nilInstance {
			runner = &godevgomod.DepSetVersion{
				InputContent:  s.inputContent,
				Prefix:        s.prefix,
				TargetVersion: s.targetVersion,
			}
		}

		if s.expectedErr != "" {
			_, err := godevop.Execute(ctx, runner)
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectedErr)
			return
		}

		op := godevop.MustExecute(ctx, runner)
		require.NotNil(t, op)
		if s.validate != nil {
			s.validate(t, op.OutputContent)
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
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.91",
			validate: func(t *testing.T, output string) {
				f, err := modfile.Parse("go.mod", []byte(output), nil)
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
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox/",
			targetVersion: "v0.0.95",
			validate: func(t *testing.T, output string) {
				require.Contains(t, output, "github.com/infinity6-ai/gox/indirectpkg v0.0.95 // indirect")
			},
		})
	})

	t.Run("Sets exact target version as specified", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require github.com/infinity6-ai/gox/commonz v0.0.1
`
		check(t, testScenario{
			name:          "Sets exact target version as specified",
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v1.2.3-beta.1",
			validate: func(t *testing.T, output string) {
				f, err := modfile.Parse("go.mod", []byte(output), nil)
				require.NoError(t, err)
				require.Len(t, f.Require, 1)
				require.Equal(t, "v1.2.3-beta.1", f.Require[0].Mod.Version)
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
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, output string) {
				f, err := modfile.Parse("go.mod", []byte(output), nil)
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
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, output string) {
				f, err := modfile.Parse("go.mod", []byte(output), nil)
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

	t.Run("Leaves content unchanged when no dependencies match prefix", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/versionz

go 1.26.1

require (
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
)
`
		check(t, testScenario{
			name:          "Leaves content unchanged when no dependencies match prefix",
			inputContent:  initial,
			prefix:        "github.com/infinity6-ai/gox",
			targetVersion: "v0.0.99",
			validate: func(t *testing.T, output string) {
				f, err := modfile.Parse("go.mod", []byte(output), nil)
				require.NoError(t, err)
				require.Len(t, f.Require, 2)
				require.Equal(t, "v1.10.2", f.Require[0].Mod.Version)
				require.Equal(t, "v1.12.1", f.Require[1].Mod.Version)
			},
		})
	})

	t.Run("Returns error when input content is empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when input content is empty",
			inputContent:  "",
			prefix:        "github.com/foo",
			targetVersion: "v0.0.99",
			expectedErr:   "input content is required",
		})
	})

	t.Run("Returns error when prefix is empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when prefix is empty",
			inputContent:  "module test\n\ngo 1.26.1\n",
			prefix:        "",
			targetVersion: "v0.0.99",
			expectedErr:   "prefix is required",
		})
	})

	t.Run("Returns error when target version is empty", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when target version is empty",
			inputContent:  "module test\n\ngo 1.26.1\n",
			prefix:        "github.com/foo",
			targetVersion: "",
			expectedErr:   "target version is required",
		})
	})

	t.Run("Returns error when input content has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when input content has invalid syntax",
			inputContent:  "this is not valid go mod syntax {{{{",
			prefix:        "github.com/foo",
			targetVersion: "v1.0.0",
			expectedErr:   "failed to parse input go.mod content",
		})
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when context is canceled",
			inputContent:  "module test\n\ngo 1.26.1\n",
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

func TestUnitDepSetVersion_JSON(t *testing.T) {
	ctx := context.Background()

	rawJSON := `{
		"input_content": "module sample\n\ngo 1.26.1\n\nrequire github.com/infinity6-ai/gox/commonz v0.0.1\n",
		"prefix": "github.com/infinity6-ai/gox",
		"target_version": "v0.0.99"
	}`

	var runner godevgomod.DepSetVersion
	err := json.Unmarshal([]byte(rawJSON), &runner)
	require.NoError(t, err)
	require.Contains(t, runner.InputContent, "module sample")
	require.Equal(t, "github.com/infinity6-ai/gox", runner.Prefix)
	require.Equal(t, "v0.0.99", runner.TargetVersion)

	op := godevop.MustExecute(ctx, &runner)
	require.Contains(t, op.OutputContent, "github.com/infinity6-ai/gox/commonz v0.0.99")

	marshaled, err := json.Marshal(op)
	require.NoError(t, err)

	var payload map[string]any
	err = json.Unmarshal(marshaled, &payload)
	require.NoError(t, err)

	require.Contains(t, payload, "input_content")
	require.Contains(t, payload, "prefix")
	require.Contains(t, payload, "target_version")
	require.Contains(t, payload, "output_content")
	require.Equal(t, op.OutputContent, payload["output_content"])
}
