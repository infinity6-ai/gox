package godevgomod_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

func TestUnitDepGetUniqueVersions_Execute(t *testing.T) {
	type testScenario struct {
		name          string
		inputContent  string
		prefix        string
		cancelContext bool
		nilInstance   bool
		expectedErr   string
		validate      func(t *testing.T, op *godevgomod.DepGetUniqueVersions)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		if s.cancelContext {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}

		var runner *godevgomod.DepGetUniqueVersions
		if !s.nilInstance {
			runner = &godevgomod.DepGetUniqueVersions{
				InputContent: s.inputContent,
				Prefix:       s.prefix,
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
			s.validate(t, op)
		}
	}

	t.Run("Extracts single unique version from multiple matching requirements", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/versionz v0.0.90
	github.com/infinity6-ai/gox/fsz v0.0.90
	github.com/spf13/cobra v1.10.2
)
`
		check(t, testScenario{
			name:         "Extracts single unique version from multiple matching requirements",
			inputContent: initial,
			prefix:       "github.com/infinity6-ai/gox",
			validate: func(t *testing.T, op *godevgomod.DepGetUniqueVersions) {
				require.Equal(t, []string{"v0.0.90"}, op.UniqueVersions)
				require.Equal(t, "v0.0.90", op.OutputContent)
			},
		})
	})

	t.Run("Extracts multiple unique versions in sorted order", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.95
	github.com/infinity6-ai/gox/versionz v0.0.90
	github.com/infinity6-ai/gox/fsz v0.0.91
	github.com/spf13/cobra v1.10.2
)
`
		check(t, testScenario{
			name:         "Extracts multiple unique versions in sorted order",
			inputContent: initial,
			prefix:       "github.com/infinity6-ai/gox/",
			validate: func(t *testing.T, op *godevgomod.DepGetUniqueVersions) {
				require.Equal(t, []string{"v0.0.90", "v0.0.91", "v0.0.95"}, op.UniqueVersions)
				require.Equal(t, "v0.0.90\nv0.0.91\nv0.0.95", op.OutputContent)
			},
		})
	})

	t.Run("Includes unique versions from matching versioned replace directives", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
)

replace github.com/infinity6-ai/gox/custom => github.com/infinity6-ai/gox/custom v0.0.99
replace github.com/infinity6-ai/gox/local => ../local
`
		check(t, testScenario{
			name:         "Includes unique versions from matching versioned replace directives",
			inputContent: initial,
			prefix:       "github.com/infinity6-ai/gox",
			validate: func(t *testing.T, op *godevgomod.DepGetUniqueVersions) {
				require.Equal(t, []string{"v0.0.90", "v0.0.99"}, op.UniqueVersions)
				require.Equal(t, "v0.0.90\nv0.0.99", op.OutputContent)
			},
		})
	})

	t.Run("Returns empty list when no dependencies match prefix", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/versionz

go 1.26.1

require (
	github.com/spf13/cobra v1.10.2
	github.com/stretchr/testify v1.12.1
)
`
		check(t, testScenario{
			name:         "Returns empty list when no dependencies match prefix",
			inputContent: initial,
			prefix:       "github.com/infinity6-ai/gox",
			validate: func(t *testing.T, op *godevgomod.DepGetUniqueVersions) {
				require.Empty(t, op.UniqueVersions)
				require.Empty(t, op.OutputContent)
			},
		})
	})

	t.Run("Prefix does not match similar module prefix without boundary", func(t *testing.T) {
		initial := `module github.com/infinity6-ai/gox/sample

go 1.26.1

require (
	github.com/infinity6-ai/gox-other/pkg v0.0.99
)
`
		check(t, testScenario{
			name:         "Prefix does not match similar module prefix without boundary",
			inputContent: initial,
			prefix:       "github.com/infinity6-ai/gox",
			validate: func(t *testing.T, op *godevgomod.DepGetUniqueVersions) {
				require.Empty(t, op.UniqueVersions)
			},
		})
	})

	t.Run("Returns error when input content is empty", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when input content is empty",
			inputContent: "",
			prefix:       "github.com/foo",
			expectedErr:  "input content is required",
		})
	})

	t.Run("Returns error when prefix is empty", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when prefix is empty",
			inputContent: "module test\n\ngo 1.26.1\n",
			prefix:       "",
			expectedErr:  "prefix is required",
		})
	})

	t.Run("Returns error when input content has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when input content has invalid syntax",
			inputContent: "invalid go mod syntax {{{",
			prefix:       "github.com/foo",
			expectedErr:  "failed to parse input go.mod content",
		})
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when context is canceled",
			inputContent:  "module test\n\ngo 1.26.1\n",
			prefix:        "github.com/foo",
			cancelContext: true,
			expectedErr:   "context canceled",
		})
	})

	t.Run("Returns error when DepGetUniqueVersions instance is nil", func(t *testing.T) {
		check(t, testScenario{
			name:        "Returns error when DepGetUniqueVersions instance is nil",
			nilInstance: true,
			prefix:      "github.com/foo",
			expectedErr: "DepGetUniqueVersions instance cannot be nil",
		})
	})
}

func TestUnitDepGetUniqueVersions_JSON(t *testing.T) {
	ctx := context.Background()

	rawJSON := `{
		"input_content": "module sample\n\ngo 1.26.1\n\nrequire github.com/infinity6-ai/gox/commonz v0.0.88\n",
		"prefix": "github.com/infinity6-ai/gox"
	}`

	var runner godevgomod.DepGetUniqueVersions
	err := json.Unmarshal([]byte(rawJSON), &runner)
	require.NoError(t, err)
	require.Contains(t, runner.InputContent, "module sample")
	require.Equal(t, "github.com/infinity6-ai/gox", runner.Prefix)

	op := godevop.MustExecute(ctx, &runner)
	require.Equal(t, []string{"v0.0.88"}, op.UniqueVersions)
	require.Equal(t, "v0.0.88", op.OutputContent)

	marshaled, err := json.Marshal(op)
	require.NoError(t, err)

	var payload map[string]any
	err = json.Unmarshal(marshaled, &payload)
	require.NoError(t, err)

	require.Contains(t, payload, "input_content")
	require.Contains(t, payload, "prefix")
	require.Contains(t, payload, "unique_versions")
	require.Contains(t, payload, "output_content")
	require.NotContains(t, payload, "versions")
}
