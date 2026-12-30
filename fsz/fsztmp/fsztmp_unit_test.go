package fsztmp_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/infinity6-ai/gox/fsz/fsztmp"
	"github.com/stretchr/testify/require"
)

// cleanupBase is a helper to clean up the generated gox-tmp-* directories from /tmp.
func cleanupBase(u *urlz.Url) {
	if u == nil || u.Path == nil {
		return
	}
	p := u.Path.String()
	// Navigate up the path to find the base dir containing "gox-tmp-"
	for p != "/" && p != "" && p != "." {
		base := filepath.Base(p)
		if strings.HasPrefix(base, "gox-tmp-") {
			_ = os.RemoveAll(p)
			return
		}
		p = filepath.Dir(p)
	}
}

func TestUnitFsztmpDir(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		args   []string
		errMsg string
		verify func(t *testing.T, u *urlz.Url)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		u, err := fsztmp.Dir(ctx, s.args...)
		defer cleanupBase(u)

		if s.errMsg != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.errMsg)
			return
		}
		require.NoError(t, err)
		require.NotNil(t, u)

		if s.verify != nil {
			s.verify(t, u)
		}
	}

	t.Run("Create temp directory without args", func(t *testing.T) {
		check(t, testScenario{
			args: nil,
			verify: func(t *testing.T, u *urlz.Url) {
				require.Equal(t, "file", u.Scheme)
				require.True(t, u.Path.HasEndingSlash())

				p := u.Path.String()
				info := filez.Stat(p)
				require.NotNil(t, info)
				require.True(t, info.IsDir())
				
				// Ensure fsz.RmTree can delete it
				err := fsz.RmTree(ctx, u)
				require.NoError(t, err)
			},
		})
	})

	t.Run("Create temp directory with single arg", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"subfolder"},
			verify: func(t *testing.T, u *urlz.Url) {
				parts := u.Path.Parts()
				require.Equal(t, "subfolder", parts[len(parts)-1])
				require.True(t, u.Path.HasEndingSlash())

				p := u.Path.String()
				info := filez.Stat(p)
				require.NotNil(t, info)
				require.True(t, info.IsDir())
			},
		})
	})

	t.Run("Create temp directory with multiple args", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"sub1", "sub2"},
			verify: func(t *testing.T, u *urlz.Url) {
				parts := u.Path.Parts()
				require.Equal(t, "sub2", parts[len(parts)-1])
				require.Equal(t, "sub1", parts[len(parts)-2])
				require.True(t, u.Path.HasEndingSlash())

				p := u.Path.String()
				info := filez.Stat(p)
				require.NotNil(t, info)
				require.True(t, info.IsDir())
			},
		})
	})

	t.Run("Create temp directory path escape error", func(t *testing.T) {
		check(t, testScenario{
			args:   []string{"../escape"},
			errMsg: "escaped",
		})
	})
}

func TestUnitFsztmpMustDir(t *testing.T) {
	ctx := context.Background()
	u := fsztmp.MustDir(ctx, "must-dir")
	defer cleanupBase(u)
	
	require.NotNil(t, u)
	require.True(t, u.Path.HasEndingSlash())
	info := filez.Stat(u.Path.String())
	require.NotNil(t, info)
	require.True(t, info.IsDir())
}

func TestUnitFsztmpFile(t *testing.T) {
	ctx := context.Background()

	type testScenario struct {
		args   []string
		errMsg string
		verify func(t *testing.T, u *urlz.Url)
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		u, err := fsztmp.File(ctx, s.args...)
		defer cleanupBase(u)

		if s.errMsg != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.errMsg)
			return
		}
		require.NoError(t, err)
		require.NotNil(t, u)

		if s.verify != nil {
			s.verify(t, u)
		}
	}

	t.Run("Create temp file without args", func(t *testing.T) {
		check(t, testScenario{
			args: nil,
			verify: func(t *testing.T, u *urlz.Url) {
				require.Equal(t, "file", u.Scheme)
				require.False(t, u.Path.HasEndingSlash())

				p := u.Path.String()
				info := filez.Stat(p)
				require.NotNil(t, info)
				require.False(t, info.IsDir())
				require.Equal(t, int64(0), info.Size())
				
				// Ensure fsz.RmTree can delete it
				err := fsz.RmTree(ctx, u)
				require.NoError(t, err)
			},
		})
	})

	t.Run("Create temp file with args", func(t *testing.T) {
		check(t, testScenario{
			args: []string{"subfolder", "test.txt"},
			verify: func(t *testing.T, u *urlz.Url) {
				parts := u.Path.Parts()
				require.Equal(t, "test.txt", parts[len(parts)-1])
				require.Equal(t, "subfolder", parts[len(parts)-2])
				require.False(t, u.Path.HasEndingSlash())

				p := u.Path.String()
				info := filez.Stat(p)
				require.NotNil(t, info)
				require.False(t, info.IsDir())
				require.Equal(t, int64(0), info.Size())
			},
		})
	})

	t.Run("Create temp file path escape error", func(t *testing.T) {
		check(t, testScenario{
			args:   []string{"sub", "../../escape.txt"},
			errMsg: "escaped",
		})
	})
}

func TestUnitFsztmpMustFile(t *testing.T) {
	ctx := context.Background()
	u := fsztmp.MustFile(ctx, "must-file.txt")
	defer cleanupBase(u)
	
	require.NotNil(t, u)
	require.False(t, u.Path.HasEndingSlash())
	info := filez.Stat(u.Path.String())
	require.NotNil(t, info)
	require.False(t, info.IsDir())
	require.Equal(t, int64(0), info.Size())
}
