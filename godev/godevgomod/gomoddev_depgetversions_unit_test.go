package godevgomod_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

func TestUnitDepGetVersions_Execute(t *testing.T) {
	type testScenario struct {
		name          string
		inputContent  string
		prefix        string
		direct        bool
		indirect      bool
		cancelContext bool
		nilInstance   bool
		expectedErr   string
		validate      func(t *testing.T, op *godevgomod.DepGetVersions)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		if s.cancelContext {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}

		var runner *godevgomod.DepGetVersions
		if !s.nilInstance {
			runner = &godevgomod.DepGetVersions{
				InputContent: s.inputContent,
				Prefix:       s.prefix,
				Direct:       s.direct,
				Indirect:     s.indirect,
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

	sampleContent := `module sample

go 1.26.1

require (
	github.com/infinity6-ai/gox/commonz v0.0.90
	github.com/infinity6-ai/gox/submod v0.0.91 // indirect
	github.com/spf13/cobra v1.10.2
	golang.org/x/mod v0.41.0 // indirect
)
`

	t.Run("Extracts all dependencies without filter in TSV format", func(t *testing.T) {
		check(t, testScenario{
			name:         "Extracts all dependencies without filter in TSV format",
			inputContent: sampleContent,
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 4)
				require.Equal(t, []godevgomod.DepVersionItem{
					{Module: "github.com/infinity6-ai/gox/commonz", Version: "v0.0.90", Direct: true},
					{Module: "github.com/infinity6-ai/gox/submod", Version: "v0.0.91", Direct: false},
					{Module: "github.com/spf13/cobra", Version: "v1.10.2", Direct: true},
					{Module: "golang.org/x/mod", Version: "v0.41.0", Direct: false},
				}, op.Dependencies)

				expectedTSV := "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue\n" +
					"github.com/infinity6-ai/gox/submod\tv0.0.91\tfalse\n" +
					"github.com/spf13/cobra\tv1.10.2\ttrue\n" +
					"golang.org/x/mod\tv0.41.0\tfalse"
				require.Equal(t, expectedTSV, op.OutputContent)
			},
		})
	})

	t.Run("Filters by prefix", func(t *testing.T) {
		check(t, testScenario{
			name:         "Filters by prefix",
			inputContent: sampleContent,
			prefix:       "github.com/infinity6-ai/gox",
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 2)
				require.Equal(t, "github.com/infinity6-ai/gox/commonz", op.Dependencies[0].Module)
				require.Equal(t, "github.com/infinity6-ai/gox/submod", op.Dependencies[1].Module)
			},
		})
	})

	t.Run("Filters only direct dependencies", func(t *testing.T) {
		check(t, testScenario{
			name:         "Filters only direct dependencies",
			inputContent: sampleContent,
			direct:       true,
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 2)
				for _, dep := range op.Dependencies {
					require.True(t, dep.Direct)
				}
				require.Equal(t, "github.com/infinity6-ai/gox/commonz", op.Dependencies[0].Module)
				require.Equal(t, "github.com/spf13/cobra", op.Dependencies[1].Module)
			},
		})
	})

	t.Run("Filters only indirect dependencies", func(t *testing.T) {
		check(t, testScenario{
			name:         "Filters only indirect dependencies",
			inputContent: sampleContent,
			indirect:     true,
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 2)
				for _, dep := range op.Dependencies {
					require.False(t, dep.Direct)
				}
				require.Equal(t, "github.com/infinity6-ai/gox/submod", op.Dependencies[0].Module)
				require.Equal(t, "golang.org/x/mod", op.Dependencies[1].Module)
			},
		})
	})

	t.Run("Filters by prefix and direct flag", func(t *testing.T) {
		check(t, testScenario{
			name:         "Filters by prefix and direct flag",
			inputContent: sampleContent,
			prefix:       "github.com/infinity6-ai/gox",
			direct:       true,
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 1)
				require.Equal(t, "github.com/infinity6-ai/gox/commonz", op.Dependencies[0].Module)
				require.True(t, op.Dependencies[0].Direct)
				require.Equal(t, "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue", op.OutputContent)
			},
		})
	})

	t.Run("Both direct and indirect set includes both", func(t *testing.T) {
		check(t, testScenario{
			name:         "Both direct and indirect set includes both",
			inputContent: sampleContent,
			prefix:       "github.com/infinity6-ai/gox",
			direct:       true,
			indirect:     true,
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Len(t, op.Dependencies, 2)
			},
		})
	})

	t.Run("Returns empty when no dependencies match prefix", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns empty when no dependencies match prefix",
			inputContent: sampleContent,
			prefix:       "github.com/nonexistent/pkg",
			validate: func(t *testing.T, op *godevgomod.DepGetVersions) {
				require.Empty(t, op.Dependencies)
				require.Empty(t, op.OutputContent)
			},
		})
	})

	t.Run("Returns error when input content is empty", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when input content is empty",
			inputContent: "",
			expectedErr:  "input content is required",
		})
	})

	t.Run("Returns error when input content has invalid syntax", func(t *testing.T) {
		check(t, testScenario{
			name:         "Returns error when input content has invalid syntax",
			inputContent: "invalid go mod syntax {{{",
			expectedErr:  "failed to parse input go.mod content",
		})
	})

	t.Run("Returns error when context is canceled", func(t *testing.T) {
		check(t, testScenario{
			name:          "Returns error when context is canceled",
			inputContent:  "module test\n\ngo 1.26.1\n",
			cancelContext: true,
			expectedErr:   "context canceled",
		})
	})

	t.Run("Returns error when DepGetVersions instance is nil", func(t *testing.T) {
		check(t, testScenario{
			name:        "Returns error when DepGetVersions instance is nil",
			nilInstance: true,
			expectedErr: "DepGetVersions instance cannot be nil",
		})
	})
}

func TestUnitDepGetVersions_JSON(t *testing.T) {
	ctx := context.Background()

	rawJSON := `{
		"input_content": "module sample\n\ngo 1.26.1\n\nrequire github.com/infinity6-ai/gox/commonz v0.0.90\n",
		"prefix": "github.com/infinity6-ai/gox",
		"direct": true
	}`

	var runner godevgomod.DepGetVersions
	err := json.Unmarshal([]byte(rawJSON), &runner)
	require.NoError(t, err)
	require.True(t, runner.Direct)

	op := godevop.MustExecute(ctx, &runner)
	require.Len(t, op.Dependencies, 1)
	require.Equal(t, "github.com/infinity6-ai/gox/commonz\tv0.0.90\ttrue", op.OutputContent)

	marshaled, err := json.Marshal(op)
	require.NoError(t, err)

	var payload map[string]any
	err = json.Unmarshal(marshaled, &payload)
	require.NoError(t, err)

	require.Contains(t, payload, "input_content")
	require.Contains(t, payload, "prefix")
	require.Contains(t, payload, "dependencies")
	require.Contains(t, payload, "output_content")
}
