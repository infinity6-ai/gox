package flowztkfszwalk_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/fsz/flowztkfszwalk"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

func TestUnitFszWalkPipe(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszwalk-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "file1.txt"), []byte("1"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "file2.txt"), []byte("2"), 0644))
	require.NoError(t, filez.CreateParentDirs(filepath.Join(tmpDir, "sub1", "nested1.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "sub1", "nested1.txt"), []byte("n1"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "sub1", "nested2.txt"), []byte("n2"), 0644))
	require.NoError(t, filez.CreateParentDirs(filepath.Join(tmpDir, "sub2", "nested3.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "sub2", "nested3.txt"), []byte("n3"), 0644))

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	type testScenario struct {
		opts          flowztkfszwalk.Options
		expectedNames []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		p := flowztkfszwalk.Walk(ctx, u, s.opts)
		require.NotNil(t, p)

		items, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
		require.NoError(t, err)

		var names []string
		for _, stat := range items {
			name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
			names = append(names, name)
		}

		require.ElementsMatch(t, s.expectedNames, names)
	}

	t.Run("Non-recursive walk produces top-level items", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszwalk.Options{
				Recursive: false,
				BatchSize: 2,
			},
			expectedNames: []string{"file1.txt", "file2.txt", "sub1", "sub2"},
		})
	})

	t.Run("Recursive walk produces all items", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszwalk.Options{
				Recursive: true,
				BatchSize: 2,
			},
			expectedNames: []string{"file1.txt", "file2.txt", "sub1", "sub2", "nested1.txt", "nested2.txt", "nested3.txt"},
		})
	})

	t.Run("Recursive walk prunes subdirectory via Filter", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszwalk.Options{
				Recursive: true,
				BatchSize: 2,
				Filter: func(stat *fsz.FileStat) error {
					name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
					if stat.Typ == fsz.TypDir && name == "sub1" {
						return fsz.ErrSkipDir
					}
					return nil
				},
			},
			expectedNames: []string{"file1.txt", "file2.txt", "sub2", "nested3.txt"},
		})
	})

	t.Run("Filter files only using ErrSkip", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszwalk.Options{
				Recursive: true,
				BatchSize: 2,
				Filter: func(stat *fsz.FileStat) error {
					if stat.Typ == fsz.TypDir {
						return fsz.ErrSkip // omit directory from output but keep walking
					}
					return nil
				},
			},
			expectedNames: []string{"file1.txt", "file2.txt", "nested1.txt", "nested2.txt", "nested3.txt"},
		})
	})

	t.Run("Filter stops early using ErrStop", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszwalk.Options{
				Recursive: false,
				BatchSize: 1,
				Filter: func(stat *fsz.FileStat) error {
					name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
					if name == "file2.txt" {
						return fsz.ErrStop // stop at file2.txt
					}
					return nil
				},
			},
			expectedNames: []string{"file1.txt"},
		})
	})
}

func TestUnitFszWalkPipeCancellation(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszwalk-cancel-test")
	defer os.RemoveAll(tmpDir)

	for i := 0; i < 50; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, filepath.Clean(filepath.Join(".", "file-"+string(rune('a'+i%26))+string(rune('0'+i%10))+".txt"))), []byte("x"), 0644))
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	p := flowztkfszwalk.Walk(ctx, u, flowztkfszwalk.Options{
		Recursive:  false,
		BufferSize: 1,
	})

	// Wait briefly to allow goroutine to handle cancellation
	time.Sleep(20 * time.Millisecond)

	items, err := flowztkcollect.Collect(context.Background(), p, scheduler.Options{})
	require.NoError(t, err)
	// Because context was cancelled immediately, zero or minimal items should have been read
	require.LessOrEqual(t, len(items), 1)
}
