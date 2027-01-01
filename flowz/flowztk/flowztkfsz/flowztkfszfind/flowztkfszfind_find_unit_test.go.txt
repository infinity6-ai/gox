package flowztkfszfind_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszfind"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

func TestUnitFszFindPipe(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszfind-test")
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
		opts          flowztkfszfind.Options
		expectedNames []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		p := flowztkfszfind.Find(ctx, u, s.opts)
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

	t.Run("Default Find emits all files recursively", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszfind.Options{
				BatchSize: 2,
			},
			expectedNames: []string{"file1.txt", "file2.txt", "nested1.txt", "nested2.txt", "nested3.txt"},
		})
	})

	t.Run("Find with filter emitting both files and dirs", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszfind.Options{
				BatchSize: 2,
				Filter: func(stat *fsz.FileStat) (omit bool, err error) {
					return false, nil // do not omit directories
				},
			},
			expectedNames: []string{"file1.txt", "file2.txt", "sub1", "sub2", "nested1.txt", "nested2.txt", "nested3.txt"},
		})
	})

	t.Run("Find with filter prunes subdirectory via ErrSkipDir", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszfind.Options{
				BatchSize: 2,
				Filter: func(stat *fsz.FileStat) (omit bool, err error) {
					name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
					if stat.Typ == fsz.TypDir && name == "sub1" {
						return true, fsz.ErrSkipDir // prune sub1
					}
					return stat.Typ == fsz.TypDir, nil // omit dirs from output
				},
			},
			expectedNames: []string{"file1.txt", "file2.txt", "nested3.txt"},
		})
	})

	t.Run("Find with filter stops early via ErrStop", func(t *testing.T) {
		check(t, testScenario{
			opts: flowztkfszfind.Options{
				BatchSize: 1,
				Filter: func(stat *fsz.FileStat) (omit bool, err error) {
					name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
					if name == "file2.txt" {
						return false, fsz.ErrStop // emit file2.txt then stop
					}
					return false, nil
				},
			},
			expectedNames: []string{"file1.txt", "file2.txt"},
		})
	})
}

func TestUnitFszFindPipeCancellation(t *testing.T) {
	tmpDir := filez.CreateTempDir("flowztkfszfind-cancel-test")
	defer os.RemoveAll(tmpDir)

	for i := 0; i < 50; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, filepath.Clean(filepath.Join(".", "file-"+string(rune('a'+i%26))+string(rune('0'+i%10))+".txt"))), []byte("x"), 0644))
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	p := flowztkfszfind.Find(ctx, u, flowztkfszfind.Options{})

	items, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.Error(t, err)
	require.Empty(t, items)
}
