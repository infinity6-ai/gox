package flowztkfszroute_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszroute"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type UserEvent struct {
	ID     int    `json:"id"`
	Tenant string `json:"tenant"`
	Event  string `json:"event"`
}

func readLocalFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func filepathJoin(dir, name string) string {
	return filepath.Join(dir, name)
}

func TestUnitFszRouteDynamicRouting(t *testing.T) {
	type testScenario struct {
		name          string
		input         []UserEvent
		maxOpenFiles  int
		expectedFiles map[string]string // Filename -> Expected content
		expectErr     string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("flowztkfszroute-test")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		in := sliceflowz.NewPipe(s.input, 2) // small batch size to force split chunking

		routePipe := flowztkfszroute.New(in, flowztkfszroute.Options[UserEvent]{
			MaxOpenFiles: s.maxOpenFiles,
			Route: func(ctx context.Context, info flowztkfszroute.Info, elem UserEvent) (*urlz.Url, error) {
				if elem.Tenant == "SKIP" {
					return nil, nil // skip this element
				}
				if elem.Tenant == "ERROR" {
					return nil, fmt.Errorf("injected error for tenant ERROR")
				}
				fileName := fmt.Sprintf("%s.ndjson", strings.ToLower(elem.Tenant))
				return urlz.MustParse("file://" + filepathJoin(tmpDir, fileName)), nil
			},
			Header: func(ctx context.Context, info flowztkfszroute.Info, u *urlz.Url, outHeaders http.Header) error {
				outHeaders.Set("X-Custom-Tenant", "true")
				return nil
			},
		})

		stats, err := flowztkcollect.Collect(ctx, routePipe, scheduler.Options{MaxRoutines: 1})

		if s.expectErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.expectErr)
			return
		}

		require.NoError(t, err)
		require.Len(t, stats, len(s.expectedFiles))

		for _, stat := range stats {
			require.NotNil(t, stat)
			filename := filepath.Base(stat.Url.Path.String())
			expectedContent, ok := s.expectedFiles[filename]
			require.True(t, ok, "unexpected file generated: %s", filename)

			content := readLocalFile(t, stat.Url.Path.String())
			require.Equal(t, expectedContent, content)
		}
	}

	t.Run("route to multiple tenant files seamlessly", func(t *testing.T) {
		check(t, testScenario{
			name: "route to multiple tenant files seamlessly",
			input: []UserEvent{
				{ID: 1, Tenant: "Alpha", Event: "login"},
				{ID: 2, Tenant: "Beta", Event: "click"},
				{ID: 3, Tenant: "Alpha", Event: "logout"},
				{ID: 4, Tenant: "SKIP", Event: "ignored"},
				{ID: 5, Tenant: "Gamma", Event: "view"},
			},
			maxOpenFiles: 10,
			expectedFiles: map[string]string{
				"alpha.ndjson": `{"id":1,"tenant":"Alpha","event":"login"}` + "\n" + `{"id":3,"tenant":"Alpha","event":"logout"}` + "\n",
				"beta.ndjson":  `{"id":2,"tenant":"Beta","event":"click"}` + "\n",
				"gamma.ndjson": `{"id":5,"tenant":"Gamma","event":"view"}` + "\n",
			},
		})
	})

	t.Run("exceed max open files limit", func(t *testing.T) {
		check(t, testScenario{
			name: "exceed max open files limit",
			input: []UserEvent{
				{ID: 1, Tenant: "T1", Event: "e"},
				{ID: 2, Tenant: "T2", Event: "e"},
				{ID: 3, Tenant: "T3", Event: "e"},
			},
			maxOpenFiles: 2,
			expectErr:    "maximum open files limit of 2 exceeded for url file://",
		})
	})

	t.Run("routing error propagation", func(t *testing.T) {
		check(t, testScenario{
			name: "routing error propagation",
			input: []UserEvent{
				{ID: 1, Tenant: "Alpha", Event: "login"},
				{ID: 2, Tenant: "ERROR", Event: "boom"},
			},
			expectErr: "injected error for tenant ERROR",
		})
	})
}
