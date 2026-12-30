package fsz_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"io/ioutil" // Added
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/encz/enczb64"
	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/infinity6-ai/gox/fsz/fsz/fszsignmethod"
	"github.com/stretchr/testify/require"
)

func TestUnitFszFileProvider(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// 1. Upload a file
	content := "hello world"
	filePath := filepath.Join(tmpDir, "test.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	err = fsz.Upload(ctx, u, nil, strings.NewReader(content))
	require.NoError(t, err)

	// 2. Stat the file
	stat, err := fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, uint64(len(content)), stat.Size)
	require.Empty(t, stat.Md5)
	require.Empty(t, stat.Etag)

	// 3. Download the file
	err = fsz.Download(ctx, u, func(found bool, headers http.Header, reader io.Reader) error {
		require.True(t, found)
		require.NotNil(t, reader)

		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.Equal(t, content, string(data))
		return nil
	})
	require.NoError(t, err)

	// 4. Delete the file
	err = fsz.Delete(ctx, u)
	require.NoError(t, err)

	// 5. Stat again, should be nil
	stat, err = fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.Nil(t, stat)
}

func TestUnitFszLs(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-ls-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// Create some files
	for i := 0; i < 5; i++ {
		filePath := filepath.Join(tmpDir, fmt.Sprintf("file%d.txt", i))
		err := os.WriteFile(filePath, fmt.Appendf(nil, "content %d", i), 0644)
		require.NoError(t, err)
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	paginator, err := fsz.Ls(ctx, u)
	require.NoError(t, err)

	require.Equal(t, "", paginator.GetCursor())

	// Paginate with max=2
	stats1, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats1, 2)
	require.Equal(t, enczb64.UrlEncode("file1.txt").String(), paginator.GetCursor())

	// Paginate with max=2
	stats2, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats2, 2)
	require.Equal(t, enczb64.UrlEncode("file3.txt").String(), paginator.GetCursor())

	// Paginate with max=2 (should get the last one)
	stats3, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats3, 1)
	require.Equal(t, "", paginator.GetCursor())

	// Paginate again, should be empty
	stats4, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats4, 0)
	require.Equal(t, "", paginator.GetCursor())
}

func TestUnitDownloadNotFound(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-notfound-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	filePath := filepath.Join(tmpDir, "nonexistent.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	err = fsz.Download(ctx, u, func(found bool, headers http.Header, reader io.Reader) error {
		require.False(t, found)
		require.Nil(t, headers)
		require.Nil(t, reader)
		return nil
	})
	require.NoError(t, err)
}

func TestUnitStatNotFound(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-stat-notfound-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	filePath := filepath.Join(tmpDir, "nonexistent.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	stat, err := fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.Nil(t, stat)
}

func TestUnitDownloadCallbackReader(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-download-callback-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	content := "some test data"
	filePath := filepath.Join(tmpDir, "data.txt")
	err := os.WriteFile(filePath, []byte(content), 0644)
	require.NoError(t, err)

	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	var downloadedData bytes.Buffer
	err = fsz.Download(ctx, u, func(found bool, headers http.Header, reader io.Reader) error {
		require.True(t, found)
		_, err := io.Copy(&downloadedData, reader)
		require.NoError(t, err)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, content, downloadedData.String())
}

func TestUnitRead(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-read-test")
	defer os.RemoveAll(tmpDir)

	existingPath := filepath.Join(tmpDir, "existing.txt")
	existingContent := "hello fsz read stream"
	err := os.WriteFile(existingPath, []byte(existingContent), 0644)
	require.NoError(t, err)

	type testScenario struct {
		urlStr        string
		cancelCtx     bool
		closeEarly    bool
		wantContent   string
		wantErrTarget error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		ctx := context.Background()
		if s.cancelCtx {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
		}

		u, err := urlz.Parse(s.urlStr)
		require.NoError(t, err)

		rc, headers, err := fsz.Read(ctx, u)
		if s.wantErrTarget != nil {
			require.Error(t, err)
			require.ErrorIs(t, err, s.wantErrTarget)
			if errors.Is(s.wantErrTarget, fsz.ErrNotFound) {
				require.ErrorIs(t, err, os.ErrNotExist)
			}
			require.Nil(t, rc)
			require.Nil(t, headers)
			return
		}

		require.NoError(t, err)
		require.NotNil(t, headers)
		require.NotNil(t, rc)

		if s.closeEarly {
			buf := make([]byte, 5)
			n, readErr := io.ReadFull(rc, buf)
			require.NoError(t, readErr)
			require.Equal(t, 5, n)
			require.Equal(t, s.wantContent[:5], string(buf))
			require.NoError(t, rc.Close())
			return
		}

		defer rc.Close()
		gotBytes, readErr := io.ReadAll(rc)
		require.NoError(t, readErr)
		require.Equal(t, s.wantContent, string(gotBytes))
	}

	t.Run("Read existing file returns stream content and headers", func(t *testing.T) {
		check(t, testScenario{
			urlStr:      "file://" + existingPath,
			wantContent: existingContent,
		})
	})

	t.Run("Read non-existent file returns ErrNotFound and os.ErrNotExist", func(t *testing.T) {
		check(t, testScenario{
			urlStr:        "file://" + filepath.Join(tmpDir, "missing.txt"),
			wantErrTarget: fsz.ErrNotFound,
		})
	})

	t.Run("Read unknown scheme returns ErrUnknownScheme", func(t *testing.T) {
		check(t, testScenario{
			urlStr:        "http://example.com/path",
			wantErrTarget: fsz.ErrUnknownScheme,
		})
	})

	t.Run("Read partial stream and early close cleans up without hang", func(t *testing.T) {
		check(t, testScenario{
			urlStr:      "file://" + existingPath,
			closeEarly:  true,
			wantContent: existingContent,
		})
	})

	t.Run("Read with cancelled context returns error", func(t *testing.T) {
		check(t, testScenario{
			urlStr:        "file://" + existingPath,
			cancelCtx:     true,
			wantErrTarget: context.Canceled,
		})
	})
}

func TestUnitMustRead(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-mustread-test")
	defer os.RemoveAll(tmpDir)

	existingPath := filepath.Join(tmpDir, "must_existing.txt")
	existingContent := "must read content"
	err := os.WriteFile(existingPath, []byte(existingContent), 0644)
	require.NoError(t, err)

	type testScenario struct {
		urlStr      string
		wantPanic   bool
		wantContent string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		u, err := urlz.Parse(s.urlStr)
		require.NoError(t, err)

		if s.wantPanic {
			require.Panics(t, func() {
				rc, _ := fsz.MustRead(ctx, u)
				if rc != nil {
					_ = rc.Close()
				}
			})
			return
		}

		rc, headers := fsz.MustRead(ctx, u)
		require.NotNil(t, headers)
		require.NotNil(t, rc)
		defer rc.Close()

		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.Equal(t, s.wantContent, string(data))
	}

	t.Run("MustRead on existing file returns content", func(t *testing.T) {
		check(t, testScenario{
			urlStr:      "file://" + existingPath,
			wantContent: existingContent,
		})
	})

	t.Run("MustRead on non-existent file panics", func(t *testing.T) {
		check(t, testScenario{
			urlStr:    "file://" + filepath.Join(tmpDir, "missing.txt"),
			wantPanic: true,
		})
	})
}

func TestUnitFszCopy(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-copy-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	type testScenario struct {
		name          string
		srcContent    string
		srcFilename   string
		destFilename  string
		expectError   bool
		expectedError string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		srcPath := filepath.Join(tmpDir, s.srcFilename)
		destPath := filepath.Join(tmpDir, s.destFilename)

		// Create source file if content is provided
		if s.srcContent != "" {
			err := os.WriteFile(srcPath, []byte(s.srcContent), 0644)
			require.NoError(t, err)
		}

		srcURL, err := urlz.Parse("file://" + srcPath)
		require.NoError(t, err)
		destURL, err := urlz.Parse("file://" + destPath)
		require.NoError(t, err)

		err = fsz.Copy(ctx, srcURL, destURL)

		if s.expectError {
			require.Error(t, err)
			if s.expectedError != "" {
				require.Contains(t, err.Error(), s.expectedError)
			}
			// Ensure destination file does not exist if copy failed as expected
			_, statErr := os.Stat(destPath)
			require.True(t, os.IsNotExist(statErr), "Destination file should not exist if copy failed")
		} else {
			require.NoError(t, err)

			// Verify destination file exists and content is correct
			destContent, err := os.ReadFile(destPath)
			require.NoError(t, err)
			require.Equal(t, s.srcContent, string(destContent))

			// Verify Stat on destination
			stat, err := fsz.Stat(ctx, destURL)
			require.NoError(t, err)
			require.NotNil(t, stat)
			require.Equal(t, uint64(len(s.srcContent)), stat.Size)
		}
	}

	t.Run("Copy existing file", func(t *testing.T) {
		check(t, testScenario{
			name:         "Copy existing file",
			srcContent:   "content for source file",
			srcFilename:  "src.txt",
			destFilename: "dest.txt",
			expectError:  false,
		})
	})

	t.Run("Copy non-existent source file", func(t *testing.T) {
		check(t, testScenario{
			name:          "Copy non-existent source file",
			srcContent:    "", // Means source file is not created
			srcFilename:   "nonexistent_src.txt",
			destFilename:  "nonexistent_dest.txt",
			expectError:   true,
			expectedError: "failed to open source file",
		})
	})

	t.Run("Copy to a new directory", func(t *testing.T) {
		check(t, testScenario{
			name:         "Copy to a new directory",
			srcContent:   "content for another source",
			srcFilename:  "src2.txt",
			destFilename: "newdir/dest2.txt",
			expectError:  false,
		})
	})

	t.Run("Overwrite existing destination file", func(t *testing.T) {
		// Create a destination file with different content first
		existingDestPath := filepath.Join(tmpDir, "overwrite_dest.txt")
		err := os.WriteFile(existingDestPath, []byte("original content"), 0644)
		require.NoError(t, err)

		check(t, testScenario{
			name:         "Overwrite existing destination file",
			srcContent:   "new content to overwrite",
			srcFilename:  "overwrite_src.txt",
			destFilename: "overwrite_dest.txt",
			expectError:  false,
		})
		// Verify the content is overwritten
		overwrittenContent, err := os.ReadFile(existingDestPath)
		require.NoError(t, err)
		require.Equal(t, "new content to overwrite", string(overwrittenContent))
	})
}

func TestUnitFszFind(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-find-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// Create some files
	files := []string{
		"a/b/c.txt",
		"a/b/d.txt",
		"a/e.txt",
		"f.txt",
		"g/h/i.log",
		"g/j.txt",
	}
	for _, f := range files {
		filePath := filepath.Join(tmpDir, f)
		err := filez.CreateParentDirs(filePath)
		require.NoError(t, err)
		err = os.WriteFile(filePath, []byte("content"), 0644)
		require.NoError(t, err)
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	paginator, err := fsz.Find(ctx, u)
	require.NoError(t, err)

	require.Equal(t, "", paginator.GetCursor())

	var foundFiles int
	for {
		stats, err := paginator.Paginate(ctx, 2)
		require.NoError(t, err)
		if len(stats) == 0 {
			require.Equal(t, "", paginator.GetCursor())
			break
		}
		foundFiles += len(stats)
		if foundFiles < len(files) {
			require.NotEmpty(t, paginator.GetCursor())
		}
	}

	require.Equal(t, len(files), foundFiles)
	require.Equal(t, "", paginator.GetCursor())
}

func TestUnitFileFsLsNonExistentDir(t *testing.T) {
	// Create a path that is guaranteed not to exist
	nonExistentDirPath := filepath.Join(t.TempDir(), "non-existent-dir")
	nonExistentDirUrl := urlz.MustParse("file://" + filepath.ToSlash(nonExistentDirPath))

	paginator, err := fsz.Ls(context.Background(), nonExistentDirUrl)

	require.NoError(t, err)
	require.NotNil(t, paginator)

	stats, paginateErr := paginator.Paginate(context.Background(), 10)
	require.NoError(t, paginateErr)
	require.Empty(t, stats)
}

func TestUnitFileFsFindNonExistentDir(t *testing.T) {
	// Create a path that is guaranteed not to exist
	nonExistentDirPath := filepath.Join(t.TempDir(), "non-existent-dir")
	nonExistentDirUrl := urlz.MustParse("file://" + filepath.ToSlash(nonExistentDirPath))

	paginator, err := fsz.Find(context.Background(), nonExistentDirUrl)

	require.NoError(t, err)      // Should not return an error
	require.NotNil(t, paginator) // Should return a non-nil paginator (fileFindPaginator)

	// Ensure it returns no results and no error on Paginate
	stats, paginateErr := paginator.Paginate(context.Background(), 10)
	require.NoError(t, paginateErr)
	require.Empty(t, stats)
}

func TestUnitFileFsLsEmptyDir(t *testing.T) {
	// Create an empty directory
	emptyDirPath := t.TempDir()
	emptyDirUrl := urlz.MustParse("file://" + filepath.ToSlash(emptyDirPath))

	paginator, err := fsz.Ls(context.Background(), emptyDirUrl)

	require.NoError(t, err)
	require.NotNil(t, paginator)

	stats, paginateErr := paginator.Paginate(context.Background(), 10)
	require.NoError(t, paginateErr)
	require.Empty(t, stats)
}

func TestUnitFileFsFindEmptyDir(t *testing.T) {
	// Create an empty directory
	emptyDirPath := t.TempDir()
	emptyDirUrl := urlz.MustParse("file://" + filepath.ToSlash(emptyDirPath))

	paginator, err := fsz.Find(context.Background(), emptyDirUrl)

	require.NoError(t, err)
	require.NotNil(t, paginator)

	stats, paginateErr := paginator.Paginate(context.Background(), 10)
	require.NoError(t, paginateErr)
	require.Empty(t, stats)
}

func TestUnitFileFsRmTree(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a directory with content
	dirToRemove := filepath.Join(tmpDir, "dir-to-remove")
	require.NoError(t, os.Mkdir(dirToRemove, 0755))
	require.NoError(t, ioutil.WriteFile(filepath.Join(dirToRemove, "file1.txt"), []byte("content"), 0644))
	subDir := filepath.Join(dirToRemove, "subdir")
	require.NoError(t, os.Mkdir(subDir, 0755))
	require.NoError(t, ioutil.WriteFile(filepath.Join(subDir, "file2.txt"), []byte("content"), 0644))

	dirUrl := urlz.MustParse("file://" + filepath.ToSlash(dirToRemove))

	err := fsz.RmTree(context.Background(), dirUrl)
	require.NoError(t, err)

	_, err = os.Stat(dirToRemove)
	require.True(t, os.IsNotExist(err), "directory should not exist after RmTree")
}

func TestUnitFileFsMoveFile(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a source file
	srcPath := filepath.Join(tmpDir, "src.txt")
	require.NoError(t, ioutil.WriteFile(srcPath, []byte("content"), 0644))

	destPath := filepath.Join(tmpDir, "dest.txt")
	srcUrl := urlz.MustParse("file://" + filepath.ToSlash(srcPath))
	destUrl := urlz.MustParse("file://" + filepath.ToSlash(destPath))

	err := fsz.Move(context.Background(), srcUrl, destUrl)
	require.NoError(t, err)

	_, err = os.Stat(srcPath)
	require.True(t, os.IsNotExist(err), "source file should not exist after move")

	_, err = os.Stat(destPath)
	require.NoError(t, err, "destination file should exist after move")

	content, err := ioutil.ReadFile(destPath)
	require.NoError(t, err)
	require.Equal(t, "content", string(content))
}

func TestUnitFileFsMoveDirFails(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a source directory with content
	srcDirPath := filepath.Join(tmpDir, "src-dir")
	require.NoError(t, os.Mkdir(srcDirPath, 0755))
	require.NoError(t, ioutil.WriteFile(filepath.Join(srcDirPath, "file.txt"), []byte("content"), 0644))

	destDirPath := filepath.Join(tmpDir, "dest-dir")
	srcUrl := urlz.MustParse("file://" + filepath.ToSlash(srcDirPath))
	destUrl := urlz.MustParse("file://" + filepath.ToSlash(destDirPath))

	err := fsz.Move(context.Background(), srcUrl, destUrl)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Move is only for files")

	// Assert source directory still exists
	_, err = os.Stat(srcDirPath)
	require.NoError(t, err, "source directory should still exist after failed move")
}

func TestUnitFszSetCursor(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-startcursor-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	for i := 0; i < 5; i++ {
		filePath := filepath.Join(tmpDir, fmt.Sprintf("file%d.txt", i))
		err := os.WriteFile(filePath, fmt.Appendf(nil, "content %d", i), 0644)
		require.NoError(t, err)
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	t.Run("Ls with SetCursor resumes pagination", func(t *testing.T) {
		p1, err := fsz.Ls(ctx, u)
		require.NoError(t, err)

		stats1, err := p1.Paginate(ctx, 2)
		require.NoError(t, err)
		require.Len(t, stats1, 2)
		cursor := p1.GetCursor()
		require.Equal(t, enczb64.UrlEncode("file1.txt").String(), cursor)

		p2, err := fsz.Ls(ctx, u)
		require.NoError(t, err)
		p2.SetCursor(cursor)

		stats2, err := p2.Paginate(ctx, 2)
		require.NoError(t, err)
		require.Len(t, stats2, 2)
		require.Equal(t, enczb64.UrlEncode("file3.txt").String(), p2.GetCursor())
		require.Equal(t, filepath.Join(tmpDir, "file2.txt"), filepath.FromSlash(stats2[0].Url.Path.String()))
		require.Equal(t, filepath.Join(tmpDir, "file3.txt"), filepath.FromSlash(stats2[1].Url.Path.String()))

		// Empty cursor resets
		p2.SetCursor("")
		statsReset, err := p2.Paginate(ctx, 2)
		require.NoError(t, err)
		require.Len(t, statsReset, 2)
		require.Equal(t, filepath.Join(tmpDir, "file0.txt"), filepath.FromSlash(statsReset[0].Url.Path.String()))
	})

	t.Run("Find with SetCursor resumes pagination", func(t *testing.T) {
		p1, err := fsz.Find(ctx, u)
		require.NoError(t, err)

		stats1, err := p1.Paginate(ctx, 2)
		require.NoError(t, err)
		require.Len(t, stats1, 2)
		cursor := p1.GetCursor()
		require.NotEmpty(t, cursor)

		p2, err := fsz.Find(ctx, u)
		require.NoError(t, err)
		p2.SetCursor(cursor)

		stats2, err := p2.Paginate(ctx, 2)
		require.NoError(t, err)
		require.Len(t, stats2, 2)

		p1Files := make(map[string]bool)
		for _, s := range stats1 {
			p1Files[s.Url.String()] = true
		}
		for _, s := range stats2 {
			require.False(t, p1Files[s.Url.String()], "resumed page should not contain items from first page")
		}
	})
}

func TestUnitFszLsLastFileRemovedBeforeNextCall(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-ls-removed-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	// Create files: file0.txt, file1.txt, file2.txt, file3.txt, file4.txt
	for i := 0; i < 5; i++ {
		filePath := filepath.Join(tmpDir, fmt.Sprintf("file%d.txt", i))
		err := os.WriteFile(filePath, fmt.Appendf(nil, "content %d", i), 0644)
		require.NoError(t, err)
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	paginator, err := fsz.Ls(ctx, u)
	require.NoError(t, err)

	// Page 1: returns file0.txt and file1.txt
	stats1, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats1, 2)
	require.Equal(t, enczb64.UrlEncode("file1.txt").String(), paginator.GetCursor())
	require.Equal(t, filepath.Join(tmpDir, "file0.txt"), filepath.FromSlash(stats1[0].Url.Path.String()))
	require.Equal(t, filepath.Join(tmpDir, "file1.txt"), filepath.FromSlash(stats1[1].Url.Path.String()))

	// Remove the last file returned (file1.txt) before the next call
	err = os.Remove(filepath.Join(tmpDir, "file1.txt"))
	require.NoError(t, err)

	// Page 2: should continue seamlessly from after file1.txt, returning file2.txt and file3.txt
	stats2, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats2, 2)
	require.Equal(t, enczb64.UrlEncode("file3.txt").String(), paginator.GetCursor())
	require.Equal(t, filepath.Join(tmpDir, "file2.txt"), filepath.FromSlash(stats2[0].Url.Path.String()))
	require.Equal(t, filepath.Join(tmpDir, "file3.txt"), filepath.FromSlash(stats2[1].Url.Path.String()))

	// Also remove file3.txt before page 3
	err = os.Remove(filepath.Join(tmpDir, "file3.txt"))
	require.NoError(t, err)

	// Page 3: should return file4.txt and cursor becomes empty
	stats3, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats3, 1)
	require.Equal(t, "", paginator.GetCursor())
	require.Equal(t, filepath.Join(tmpDir, "file4.txt"), filepath.FromSlash(stats3[0].Url.Path.String()))

	// Page 4: empty
	stats4, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats4, 0)
	require.Equal(t, "", paginator.GetCursor())
}

func TestUnitFszFindLastFileRemovedBeforeNextCall(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-find-removed-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	files := []string{
		"a/b/c.txt",
		"a/b/d.txt",
		"a/e.txt",
		"f.txt",
		"g/h/i.log",
		"g/j.txt",
	}
	for _, f := range files {
		filePath := filepath.Join(tmpDir, f)
		err := filez.CreateParentDirs(filePath)
		require.NoError(t, err)
		err = os.WriteFile(filePath, []byte("content"), 0644)
		require.NoError(t, err)
	}

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	paginator, err := fsz.Find(ctx, u)
	require.NoError(t, err)

	// Page 1: returns a/b/c.txt and a/b/d.txt
	stats1, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats1, 2)
	cursor1 := paginator.GetCursor()
	require.Equal(t, enczb64.UrlEncode("a/b/d.txt").String(), cursor1)

	// Remove the last file of page 1 (a/b/d.txt) and even a/b/c.txt
	require.NoError(t, os.Remove(filepath.Join(tmpDir, "a/b/d.txt")))
	require.NoError(t, os.Remove(filepath.Join(tmpDir, "a/b/c.txt")))

	// Page 2 on same paginator: should return a/e.txt and f.txt
	stats2, err := paginator.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats2, 2)
	cursor2 := paginator.GetCursor()
	require.Equal(t, enczb64.UrlEncode("f.txt").String(), cursor2)
	require.Equal(t, filepath.Join(tmpDir, "a/e.txt"), filepath.FromSlash(stats2[0].Url.Path.String()))
	require.Equal(t, filepath.Join(tmpDir, "f.txt"), filepath.FromSlash(stats2[1].Url.Path.String()))

	// Remove f.txt before resuming with a new paginator using SetCursor
	require.NoError(t, os.Remove(filepath.Join(tmpDir, "f.txt")))

	p2, err := fsz.Find(ctx, u)
	require.NoError(t, err)
	p2.SetCursor(cursor2)

	// Page 3: should return g/h/i.log and g/j.txt
	stats3, err := p2.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats3, 2)
	require.Equal(t, "", p2.GetCursor())
	require.Equal(t, filepath.Join(tmpDir, "g/h/i.log"), filepath.FromSlash(stats3[0].Url.Path.String()))
	require.Equal(t, filepath.Join(tmpDir, "g/j.txt"), filepath.FromSlash(stats3[1].Url.Path.String()))

	// Page 4: empty
	stats4, err := p2.Paginate(ctx, 2)
	require.NoError(t, err)
	require.Len(t, stats4, 0)
	require.Equal(t, "", p2.GetCursor())
}

func TestUnitFszLsAndFindDirectoryEndingSlash(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-endingslash-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "file1.txt"), []byte("1"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "file2.txt"), []byte("2"), 0644))
	require.NoError(t, filez.CreateParentDirs(filepath.Join(tmpDir, "dir1", "nested.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "dir1", "nested.txt"), []byte("nested"), 0644))
	require.NoError(t, filez.CreateParentDirs(filepath.Join(tmpDir, "dir2", "sub", "deep.txt")))
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "dir2", "sub", "deep.txt"), []byte("deep"), 0644))

	u, err := urlz.Parse("file://" + tmpDir)
	require.NoError(t, err)

	t.Run("Ls returns directories with HasEndingSlash true and files with false", func(t *testing.T) {
		p, err := fsz.Ls(ctx, u)
		require.NoError(t, err)

		stats, err := p.Paginate(ctx, 10)
		require.NoError(t, err)
		require.Len(t, stats, 4) // dir1, dir2, file1.txt, file2.txt

		statMap := make(map[string]*fsz.FileStat)
		for _, s := range stats {
			statMap[filepath.Base(filepath.Clean(s.Url.Path.String()))] = s
		}

		require.Contains(t, statMap, "dir1")
		require.True(t, statMap["dir1"].Url.Path.HasEndingSlash(), "dir1 must have ending slash")
		require.Equal(t, fsz.TypDir, statMap["dir1"].Typ)

		require.Contains(t, statMap, "dir2")
		require.True(t, statMap["dir2"].Url.Path.HasEndingSlash(), "dir2 must have ending slash")
		require.Equal(t, fsz.TypDir, statMap["dir2"].Typ)

		require.Contains(t, statMap, "file1.txt")
		require.False(t, statMap["file1.txt"].Url.Path.HasEndingSlash(), "file1.txt must not have ending slash")
		require.Equal(t, fsz.TypFile, statMap["file1.txt"].Typ)

		require.Contains(t, statMap, "file2.txt")
		require.False(t, statMap["file2.txt"].Url.Path.HasEndingSlash(), "file2.txt must not have ending slash")
		require.Equal(t, fsz.TypFile, statMap["file2.txt"].Typ)
	})

	t.Run("Find never returns directories", func(t *testing.T) {
		p, err := fsz.Find(ctx, u)
		require.NoError(t, err)

		stats, err := p.Paginate(ctx, 10)
		require.NoError(t, err)
		// Should only return files: dir1/nested.txt, dir2/sub/deep.txt, file1.txt, file2.txt
		require.Len(t, stats, 4)

		for _, s := range stats {
			require.False(t, s.Url.Path.HasEndingSlash(), "Find result must not have ending slash (only files): %s", s.Url.String())
			filePath := filepath.FromSlash(s.Url.Path.String())
			info, err := os.Stat(filePath)
			require.NoError(t, err)
			require.False(t, info.IsDir(), "Find result must be a file, not directory: %s", filePath)
		}
	})
}

func TestUnitFszListerAndFinderWalker(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-walker-test")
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

	t.Run("Lister streams all items in pages and reports cursor", func(t *testing.T) {
		var allPages [][]*fsz.FileStat
		var cursors []string

		err := fsz.Lister(ctx, u, fsz.Walker{
			PageSize: 2,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				allPages = append(allPages, page)
				cursors = append(cursors, nextCursor)
				return nil
			},
		})
		require.NoError(t, err)

		// Top level has 4 entries: file1.txt, file2.txt, sub1, sub2
		require.Len(t, allPages, 2)
		require.Len(t, allPages[0], 2)
		require.Len(t, allPages[1], 2)
		require.NotEmpty(t, cursors[0])
		require.Equal(t, "", cursors[1])
	})

	t.Run("Lister stops early on ErrStop", func(t *testing.T) {
		var pagesCount int

		err := fsz.Lister(ctx, u, fsz.Walker{
			PageSize: 2,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				pagesCount++
				return fsz.ErrStop
			},
		})
		require.NoError(t, err)
		require.Equal(t, 1, pagesCount)
	})

	t.Run("Finder streams all files recursively without directories", func(t *testing.T) {
		var collectedFiles []string
		var cursors []string

		err := fsz.Finder(ctx, u, fsz.Walker{
			PageSize: 2,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				for _, f := range page {
					require.False(t, f.Url.Path.HasEndingSlash())
					collectedFiles = append(collectedFiles, filepath.Base(f.Url.Path.String()))
				}
				cursors = append(cursors, nextCursor)
				return nil
			},
		})
		require.NoError(t, err)

		// 5 files total: file1.txt, file2.txt, nested1.txt, nested2.txt, nested3.txt
		require.Len(t, collectedFiles, 5)
		require.Len(t, cursors, 3) // pages of 2, 2, 1
		require.NotEmpty(t, cursors[0])
		require.NotEmpty(t, cursors[1])
		require.Equal(t, "", cursors[2])
	})

	t.Run("Finder stops early on ErrStop", func(t *testing.T) {
		var filesCount int

		err := fsz.Finder(ctx, u, fsz.Walker{
			PageSize: 2,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				filesCount += len(page)
				return fsz.ErrStop
			},
		})
		require.NoError(t, err)
		require.Equal(t, 2, filesCount)
	})

	t.Run("Finder resumes with StartCursor", func(t *testing.T) {
		var firstCursor string

		err := fsz.Finder(ctx, u, fsz.Walker{
			PageSize: 2,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				firstCursor = nextCursor
				return fsz.ErrStop
			},
		})
		require.NoError(t, err)
		require.NotEmpty(t, firstCursor)

		var resumedFiles []string
		err = fsz.Finder(ctx, u, fsz.Walker{
			StartCursor: firstCursor,
			PageSize:    10,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				for _, f := range page {
					resumedFiles = append(resumedFiles, filepath.Base(f.Url.Path.String()))
				}
				return nil
			},
		})
		require.NoError(t, err)
		require.Len(t, resumedFiles, 3) // 5 total - 2 = 3
	})

	t.Run("Cursor is base64url encoded and decodes correctly", func(t *testing.T) {
		var cursor string

		err := fsz.Finder(ctx, u, fsz.Walker{
			PageSize: 1,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				cursor = nextCursor
				return fsz.ErrStop
			},
		})
		require.NoError(t, err)
		require.NotEmpty(t, cursor)

		// Must decode successfully with enczb64.UrlDecode
		decoded, err := enczb64.UrlDecode(cursor)
		require.NoError(t, err)
		require.NotEmpty(t, decoded.String())
		require.Equal(t, "file1.txt", decoded.String())
	})
}

func TestUnitFileFsSign(t *testing.T) {
	ctx := context.Background()
	u := urlz.MustParse("file:///tmp/test.txt")

	type testScenario struct {
		method fszsignmethod.SignMethod
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		signedURL, err := fsz.Sign(ctx, s.method, u, 5*time.Minute)
		require.Error(t, err)
		require.ErrorIs(t, err, fsz.ErrUnsupportedOperation)
		require.Empty(t, signedURL)
	}

	t.Run("Sign GET returns ErrUnsupportedOperation", func(t *testing.T) {
		check(t, testScenario{
			method: fszsignmethod.SignMethodGet,
		})
	})

	t.Run("Sign PUT returns ErrUnsupportedOperation", func(t *testing.T) {
		check(t, testScenario{
			method: fszsignmethod.SignMethodPut,
		})
	})

	t.Run("Sign DELETE returns ErrUnsupportedOperation", func(t *testing.T) {
		check(t, testScenario{
			method: fszsignmethod.SignMethodDelete,
		})
	})
}

func TestUnitFszFinderFilter(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-find-filter-test")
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
		filter        func(stat *fsz.FileStat) (omit bool, err error)
		expectedFiles []string
		expectedDirs  []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var files []string
		var dirs []string

		err := fsz.Finder(ctx, u, fsz.Walker{
			PageSize: 10,
			Filter:   s.filter,
			Pager: func(page []*fsz.FileStat, nextCursor string) error {
				for _, stat := range page {
					name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
					if stat.Typ == fsz.TypDir {
						require.True(t, stat.Url.Path.HasEndingSlash())
						dirs = append(dirs, name)
					} else {
						require.Equal(t, fsz.TypFile, stat.Typ)
						require.False(t, stat.Url.Path.HasEndingSlash())
						files = append(files, name)
					}
				}
				return nil
			},
		})
		require.NoError(t, err)
		require.ElementsMatch(t, s.expectedFiles, files, "files do not match")
		require.ElementsMatch(t, s.expectedDirs, dirs, "dirs do not match")
	}

	t.Run("Default Finder without filter emits only files", func(t *testing.T) {
		check(t, testScenario{
			filter:        nil,
			expectedFiles: []string{"file1.txt", "file2.txt", "nested1.txt", "nested2.txt", "nested3.txt"},
			expectedDirs:  nil,
		})
	})

	t.Run("Finder with filter including directories emits both files and dirs", func(t *testing.T) {
		check(t, testScenario{
			filter: func(stat *fsz.FileStat) (omit bool, err error) {
				return false, nil // do not omit anything
			},
			expectedFiles: []string{"file1.txt", "file2.txt", "nested1.txt", "nested2.txt", "nested3.txt"},
			expectedDirs:  []string{"sub1", "sub2"},
		})
	})

	t.Run("Finder with filter skips subtree via ErrSkipDir", func(t *testing.T) {
		check(t, testScenario{
			filter: func(stat *fsz.FileStat) (omit bool, err error) {
				name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
				if stat.Typ == fsz.TypDir && name == "sub1" {
					return true, fsz.ErrSkipDir // omit sub1 and skip descending into it
				}
				return false, nil
			},
			expectedFiles: []string{"file1.txt", "file2.txt", "nested3.txt"},
			expectedDirs:  []string{"sub2"},
		})
	})

	t.Run("Finder with filter stops early via ErrStop", func(t *testing.T) {
		check(t, testScenario{
			filter: func(stat *fsz.FileStat) (omit bool, err error) {
				name := filepath.Base(filepath.Clean(stat.Url.Path.String()))
				if name == "file2.txt" {
					return false, fsz.ErrStop // emit file2.txt then stop
				}
				return false, nil
			},
			expectedFiles: []string{"file1.txt", "file2.txt"},
			expectedDirs:  nil,
		})
	})
}

func TestUnitFszStatDirectory(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-stat-dir-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	subDir := filepath.Join(tmpDir, "mysubdir")
	require.NoError(t, os.MkdirAll(subDir, 0755))

	// Stat without ending slash in URL
	u, err := urlz.Parse("file://" + filepath.ToSlash(subDir))
	require.NoError(t, err)

	stat, err := fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, fsz.TypDir, stat.Typ)
	require.True(t, stat.Url.Path.HasEndingSlash())
	require.Equal(t, uint64(0), stat.Size)
}

type mockWriteCloser struct {
	bytes.Buffer
	closed bool
}

func (m *mockWriteCloser) Close() error {
	m.closed = true
	return nil
}

type mockFsProvider struct{}

func (m *mockFsProvider) Get(ctx context.Context, url *urlz.Url, opts fsz.GetOptions) (*fsz.FileStat, io.ReadCloser, error) {
	return &fsz.FileStat{Url: url, Size: 42, Headers: make(http.Header)}, io.NopCloser(strings.NewReader("mock")), nil
}
func (m *mockFsProvider) Stat(ctx context.Context, url *urlz.Url, opts fsz.StatOptions) (*fsz.FileStat, error) {
	return &fsz.FileStat{Url: url, Size: 42}, nil
}
func (m *mockFsProvider) Digest(ctx context.Context, stat *fsz.FileStat, opts fsz.DigestOptions) error {
	stat.Md5 = "bW9ja01kNQ=="
	stat.Etag = "bW9ja01kNQ=="
	return nil
}
func (m *mockFsProvider) Upload(ctx context.Context, url *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
	return nil
}
func (m *mockFsProvider) Write(ctx context.Context, url *urlz.Url, opts fsz.WriteOptions) (io.WriteCloser, error) {
	return &mockWriteCloser{}, nil
}
func (m *mockFsProvider) Delete(ctx context.Context, url *urlz.Url, opts fsz.DeleteOptions) error {
	return nil
}
func (m *mockFsProvider) Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts fsz.CopyOptions) error {
	return nil
}
func (m *mockFsProvider) Lister(ctx context.Context, prefix *urlz.Url, walker fsz.Walker, opts fsz.ListerOptions) error {
	return nil
}
func (m *mockFsProvider) Finder(ctx context.Context, prefix *urlz.Url, walker fsz.Walker, opts fsz.FinderOptions) error {
	return nil
}
func (m *mockFsProvider) Sign(ctx context.Context, url *urlz.Url, opts fsz.SignOptions) (string, error) {
	return "signed", nil
}
func (m *mockFsProvider) RmTree(ctx context.Context, url *urlz.Url, opts fsz.RmTreeOptions) error {
	return nil
}
func (m *mockFsProvider) Move(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts fsz.MoveOptions) error {
	return nil
}

func TestUnitFszUnknownScheme(t *testing.T) {
	ctx := context.Background()

	uUnknown := &urlz.Url{Scheme: "unknown"}
	_, err := fsz.Stat(ctx, uUnknown)
	require.ErrorIs(t, err, fsz.ErrUnknownScheme)
}

func TestUnitFszRegister(t *testing.T) {
	ctx := context.Background()
	scheme := "custommock"
	mock := &mockFsProvider{}

	fsz.Register(scheme, mock)

	u := &urlz.Url{Scheme: scheme}
	stat, err := fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, uint64(42), stat.Size)
}

func TestUnitFszRegisterFS(t *testing.T) {
	ctx := context.Background()
	scheme := "scopedmock"
	mock := &mockFsProvider{}

	u := &urlz.Url{Scheme: scheme}

	// Before registration
	_, err := fsz.Stat(ctx, u)
	require.ErrorIs(t, err, fsz.ErrUnknownScheme)

	// Scoped registration
	closer := fsz.RegisterFS(ctx, scheme, mock)
	stat, err := fsz.Stat(ctx, u)
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, uint64(42), stat.Size)

	// After closing
	require.NoError(t, closer.Close())
	_, err = fsz.Stat(ctx, u)
	require.ErrorIs(t, err, fsz.ErrUnknownScheme)
}

func TestUnitFszGet(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-get-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	content := "hello fsz get"
	filePath := filepath.Join(tmpDir, "get_test.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	err = fsz.Upload(ctx, u, nil, strings.NewReader(content))
	require.NoError(t, err)

	stat, rc, err := fsz.Get(ctx, u)
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, uint64(len(content)), stat.Size)
	require.NotNil(t, rc)
	defer rc.Close()

	data, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.Equal(t, content, string(data))

	// Test MustGet
	stat2, rc2 := fsz.MustGet(ctx, u)
	defer rc2.Close()
	require.NotNil(t, stat2)
	data2, err := io.ReadAll(rc2)
	require.NoError(t, err)
	require.Equal(t, content, string(data2))

	// Test not found
	uNotFound, err := urlz.Parse("file://" + filepath.Join(tmpDir, "nonexistent.txt"))
	require.NoError(t, err)
	stat3, rc3, err := fsz.Get(ctx, uNotFound)
	require.ErrorIs(t, err, fsz.ErrNotFound)
	require.Nil(t, rc3)
	require.Nil(t, stat3)
}

func TestUnitFszWithOptions(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-with-options-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	content := "testing with options"
	filePath := filepath.Join(tmpDir, "opts_test.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	// UploadWithOptions
	err = fsz.UploadWithOptions(ctx, u, strings.NewReader(content), fsz.UploadOptions{})
	require.NoError(t, err)

	// StatWithOptions
	stat, err := fsz.StatWithOptions(ctx, u, fsz.StatOptions{})
	require.NoError(t, err)
	require.NotNil(t, stat)
	require.Equal(t, uint64(len(content)), stat.Size)

	// GetWithOptions
	statGet, rc, err := fsz.GetWithOptions(ctx, u, fsz.GetOptions{})
	require.NoError(t, err)
	require.NotNil(t, statGet)
	require.NotNil(t, rc)
	defer rc.Close()

	data, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.Equal(t, content, string(data))

	// MustGetWithOptions
	statMust, rcMust := fsz.MustGetWithOptions(ctx, u, fsz.GetOptions{})
	defer rcMust.Close()
	require.NotNil(t, statMust)

	// DeleteWithOptions
	err = fsz.DeleteWithOptions(ctx, u, fsz.DeleteOptions{})
	require.NoError(t, err)

	// Stat after delete
	statAfter, err := fsz.StatWithOptions(ctx, u, fsz.StatOptions{})
	require.NoError(t, err)
	require.Nil(t, statAfter)
}

func TestUnitFszGetRange(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-range-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()
	content := "0123456789abcdef" // 16 bytes
	filePath := filepath.Join(tmpDir, "range_test.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	err = fsz.Upload(ctx, u, nil, strings.NewReader(content))
	require.NoError(t, err)

	type testScenario struct {
		offset uint64
		length optionalz.Optional[uint64]
		want   string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		stat, rc, err := fsz.GetWithOptions(ctx, u, fsz.GetOptions{
			Range: &fsz.ByteRange{
				Offset: s.offset,
				Length: s.length,
			},
		})
		require.NoError(t, err)
		require.NotNil(t, stat)
		require.NotNil(t, rc)
		defer rc.Close()

		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.Equal(t, s.want, string(data))
	}

	t.Run("Offset only reads to EOF", func(t *testing.T) {
		check(t, testScenario{
			offset: 4,
			want:   "456789abcdef",
		})
	})

	t.Run("Offset with length reads specific slice", func(t *testing.T) {
		check(t, testScenario{
			offset: 2,
			length: optionalz.Present[uint64](5),
			want:   "23456",
		})
	})

	t.Run("Offset zero with length reads prefix", func(t *testing.T) {
		check(t, testScenario{
			offset: 0,
			length: optionalz.Present[uint64](4),
			want:   "0123",
		})
	})

	t.Run("Present length zero returns zero bytes", func(t *testing.T) {
		check(t, testScenario{
			offset: 8,
			length: optionalz.Present[uint64](0),
			want:   "",
		})
	})

	t.Run("Length exceeding remaining bytes reads to EOF", func(t *testing.T) {
		check(t, testScenario{
			offset: 10,
			length: optionalz.Present[uint64](100),
			want:   "abcdef",
		})
	})
}

func TestUnitFszWrite(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-write-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	t.Run("Write and Read Back", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "write_test.txt")
		u, err := urlz.Parse("file://" + filePath)
		require.NoError(t, err)

		wc, err := fsz.Write(ctx, u)
		require.NoError(t, err)
		require.NotNil(t, wc)

		content := "streaming write hello world"
		_, err = wc.Write([]byte(content))
		require.NoError(t, err)
		require.NoError(t, wc.Close())

		stat, rc, err := fsz.Get(ctx, u)
		require.NoError(t, err)
		defer rc.Close()
		require.Equal(t, uint64(len(content)), stat.Size)

		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.Equal(t, content, string(data))
	})

	t.Run("MustWrite and WriteWithOptions", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "write_opts_test.txt")
		u, err := urlz.Parse("file://" + filePath)
		require.NoError(t, err)

		headers := make(http.Header)
		headers.Set("Content-Type", "text/plain")

		wc := fsz.MustWriteWithOptions(ctx, u, fsz.WriteOptions{
			Headers:     headers,
			ContentType: "text/plain",
		})
		require.NotNil(t, wc)

		content := "must write with options"
		_, err = wc.Write([]byte(content))
		require.NoError(t, err)
		require.NoError(t, wc.Close())

		stat, rc, err := fsz.Get(ctx, u)
		require.NoError(t, err)
		defer rc.Close()
		require.Equal(t, uint64(len(content)), stat.Size)

		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.Equal(t, content, string(data))
	})

	t.Run("MustWrite simple", func(t *testing.T) {
		filePath := filepath.Join(tmpDir, "must_write_test.txt")
		u, err := urlz.Parse("file://" + filePath)
		require.NoError(t, err)

		wc := fsz.MustWrite(ctx, u)
		require.NotNil(t, wc)
		_, err = wc.Write([]byte("simple must write"))
		require.NoError(t, err)
		require.NoError(t, wc.Close())
	})
}

func TestUnitFszWriteContext(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-write-ctx-test")
	defer os.RemoveAll(tmpDir)

	filePath := filepath.Join(tmpDir, "write_ctx.txt")
	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	t.Run("Pre-canceled context returns error", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		wc, err := fsz.Write(canceledCtx, u)
		require.Error(t, err)
		require.Nil(t, wc)
	})

	t.Run("Context canceled during write returns error on write", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		wc, err := fsz.Write(ctx, u)
		require.NoError(t, err)
		require.NotNil(t, wc)

		_, err = wc.Write([]byte("before cancel"))
		require.NoError(t, err)

		cancel()

		_, err = wc.Write([]byte("after cancel"))
		require.Error(t, err)
		require.NoError(t, wc.Close())
	})
}

func TestUnitFszDigest(t *testing.T) {
	tmpDir := filez.CreateTempDir("fsz-digest-test")
	defer os.RemoveAll(tmpDir)

	ctx := context.Background()

	content := "hello world digest content"
	filePath := filepath.Join(tmpDir, "test.txt")
	err := os.WriteFile(filePath, []byte(content), 0644)
	require.NoError(t, err)

	u, err := urlz.Parse("file://" + filePath)
	require.NoError(t, err)

	h := md5.Sum([]byte(content))
	wantMd5 := enczb64.StdEncode(h[:]).String()

	t.Run("Digest computes base64 MD5 and ETag on stat", func(t *testing.T) {
		stat, err := fsz.Stat(ctx, u)
		require.NoError(t, err)
		require.NotNil(t, stat)
		require.Empty(t, stat.Md5)
		require.Empty(t, stat.Etag)

		err = fsz.Digest(ctx, stat)
		require.NoError(t, err)
		require.Equal(t, wantMd5, stat.Md5)
		require.Equal(t, wantMd5, stat.Etag)
		require.Equal(t, uint64(len(content)), stat.Size)
		require.Equal(t, fsz.TypFile, stat.Typ)
	})

	t.Run("Digest fills missing fields on minimal stat", func(t *testing.T) {
		stat := &fsz.FileStat{Url: u}
		err := fsz.Digest(ctx, stat)
		require.NoError(t, err)
		require.Equal(t, wantMd5, stat.Md5)
		require.Equal(t, wantMd5, stat.Etag)
		require.Equal(t, uint64(len(content)), stat.Size)
		require.Equal(t, fsz.TypFile, stat.Typ)
		require.NotNil(t, stat.UpdatedAt)
		require.NotNil(t, stat.Headers)
	})

	t.Run("Digest on directory is a no-op", func(t *testing.T) {
		dirUrl, err := urlz.Parse("file://" + tmpDir)
		require.NoError(t, err)

		stat, err := fsz.Stat(ctx, dirUrl)
		require.NoError(t, err)
		require.NotNil(t, stat)
		require.Equal(t, fsz.TypDir, stat.Typ)

		err = fsz.Digest(ctx, stat)
		require.NoError(t, err)
		require.Empty(t, stat.Md5)
		require.Empty(t, stat.Etag)
	})

	t.Run("Digest on non-existent file returns ErrNotFound", func(t *testing.T) {
		missingUrl, err := urlz.Parse("file://" + filepath.Join(tmpDir, "does-not-exist.txt"))
		require.NoError(t, err)

		stat := &fsz.FileStat{Url: missingUrl}
		err = fsz.Digest(ctx, stat)
		require.Error(t, err)
		require.ErrorIs(t, err, fsz.ErrNotFound)
	})

	t.Run("Digest with canceled context returns error", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()

		stat := &fsz.FileStat{Url: u}
		err := fsz.Digest(canceledCtx, stat)
		require.Error(t, err)
	})

	t.Run("Digest with nil stat or nil url returns error", func(t *testing.T) {
		err := fsz.Digest(ctx, nil)
		require.Error(t, err)

		err = fsz.Digest(ctx, &fsz.FileStat{Url: nil})
		require.Error(t, err)
	})

	t.Run("MustDigest succeeds on valid file", func(t *testing.T) {
		stat := &fsz.FileStat{Url: u}
		require.NotPanics(t, func() {
			fsz.MustDigest(ctx, stat)
		})
		require.Equal(t, wantMd5, stat.Md5)
		require.Equal(t, wantMd5, stat.Etag)
	})

	t.Run("MustDigest panics on error", func(t *testing.T) {
		missingUrl, err := urlz.Parse("file://" + filepath.Join(tmpDir, "missing-must.txt"))
		require.NoError(t, err)

		stat := &fsz.FileStat{Url: missingUrl}
		require.Panics(t, func() {
			fsz.MustDigest(ctx, stat)
		})
	})

	t.Run("Digest with mock provider sets mock digest", func(t *testing.T) {
		cleanup := fsz.RegisterFS(ctx, "mockdigest", &mockFsProvider{})
		defer cleanup.Close()

		mockUrl := &urlz.Url{Scheme: "mockdigest"}
		stat := &fsz.FileStat{Url: mockUrl}

		err := fsz.Digest(ctx, stat)
		require.NoError(t, err)
		require.Equal(t, "bW9ja01kNQ==", stat.Md5)
		require.Equal(t, "bW9ja01kNQ==", stat.Etag)
	})
}
