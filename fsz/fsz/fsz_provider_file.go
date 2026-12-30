package fsz

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/encz/enczb64"
	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
)

type limitReadCloser struct {
	io.Reader
	io.Closer
}

func providerFile() FsProvider {
	return &fileFs{}
}

type fileFs struct{}

func (ff *fileFs) Digest(ctx context.Context, stat *FileStat, opts DigestOptions) error {
	if stat == nil {
		return fmt.Errorf("stat cannot be nil")
	}
	if stat.Url == nil {
		return fmt.Errorf("stat.Url cannot be nil")
	}
	if stat.Typ == TypDir {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context error before digest: %w", err)
	}

	p := stat.Url.Path.String()
	file, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%w: %w: %s", ErrNotFound, os.ErrNotExist, p)
		}
		return fmt.Errorf("failed to open file %s for digest: %w", p, err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat file %s: %w", p, err)
	}

	if info.IsDir() {
		stat.Typ = TypDir
		stat.Size = 0
		if !stat.Url.Path.HasEndingSlash() {
			cloned := stat.Url.Clone()
			cloned.Path = cloned.Path.SetEndingSlash(true)
			stat.Url = cloned
		}
		return nil
	}

	if stat.Typ == "" {
		stat.Typ = TypFile
	}
	if stat.Size == 0 {
		stat.Size = uint64(info.Size())
	}
	if stat.UpdatedAt == nil {
		modTime := info.ModTime()
		stat.UpdatedAt = &modTime
	}
	if stat.CreatedAt == nil {
		stat.CreatedAt = filez.GetCreatedAt(p)
	}
	if stat.Headers == nil {
		stat.Headers = make(http.Header)
	}

	h := md5.New()
	buf := make([]byte, 64*1024)
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context error during digest calculation for %s: %w", p, err)
		}
		n, err := file.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("failed to read file %s for digest: %w", p, err)
		}
	}

	md5B64 := enczb64.StdEncode(h.Sum(nil)).String()
	stat.Md5 = md5B64
	stat.Etag = md5B64
	return nil
}

func (ff *fileFs) Stat(ctx context.Context, url *urlz.Url, opts StatOptions) (*FileStat, error) {
	p := url.Path.String()
	info := filez.Stat(p)
	if info == nil {
		return nil, nil
	}

	isDir := info.IsDir()
	typ := TypFile
	size := uint64(info.Size())
	statUrl := url
	if isDir {
		typ = TypDir
		size = 0
		if !statUrl.Path.HasEndingSlash() {
			cloned := statUrl.Clone()
			cloned.Path = cloned.Path.SetEndingSlash(true)
			statUrl = cloned
		}
	}

	return &FileStat{
		Typ:       typ,
		Url:       statUrl,
		Size:      size,
		CreatedAt: filez.GetCreatedAt(p),
		UpdatedAt: filez.GetUpdatedAt(p),
		Headers:   make(http.Header),
	}, nil
}

func (ff *fileFs) Write(ctx context.Context, url *urlz.Url, opts WriteOptions) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error: %w", err)
	}
	p := url.Path.String()
	if err := filez.CreateParentDirs(p); err != nil {
		return nil, fmt.Errorf("failed to create parent directories for %s: %w", p, err)
	}
	file, err := os.Create(p)
	if err != nil {
		return nil, fmt.Errorf("failed to create file %s: %w", p, err)
	}
	return file, nil
}

func (ff *fileFs) Upload(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions) error {
	return UploadFromWriter(ctx, url, reader, opts, ff.Write)
}

func (ff *fileFs) Get(ctx context.Context, url *urlz.Url, opts GetOptions) (*FileStat, io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	p := url.Path.String()
	info := filez.Stat(p)
	if info == nil {
		return nil, nil, fmt.Errorf("%w: %w: %s", ErrNotFound, os.ErrNotExist, p)
	}

	file, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, fmt.Errorf("%w: %w: %s", ErrNotFound, os.ErrNotExist, p)
		}
		return nil, nil, fmt.Errorf("failed to open file %s: %w", p, err)
	}

	dfz := deferz.New(ctx)
	defer dfz.Close()
	dfz.Add(func() { _ = file.Close() })

	stat := &FileStat{
		Typ:       TypFile,
		Url:       url,
		Size:      uint64(info.Size()),
		CreatedAt: filez.GetCreatedAt(p),
		UpdatedAt: filez.GetUpdatedAt(p),
		Headers:   make(http.Header),
	}

	var rc io.ReadCloser = file

	if opts.Range != nil {
		if opts.Range.Offset > 0 {
			if _, err := file.Seek(int64(opts.Range.Offset), io.SeekStart); err != nil {
				return nil, nil, fmt.Errorf("failed to seek to offset %d for %s: %w", opts.Range.Offset, p, err)
			}
		}

		if limit, ok := opts.Range.Length.Get(); ok {
			if limit == 0 {
				return stat, io.NopCloser(bytes.NewReader(nil)), nil
			}
			rc = &limitReadCloser{
				Reader: io.LimitReader(file, int64(limit)),
				Closer: file,
			}
		}
	}

	dfz.Detach()
	return stat, rc, nil
}

func (ff *fileFs) Delete(ctx context.Context, url *urlz.Url, opts DeleteOptions) error {
	p := url.Path.String()
	return filez.Remove(p)
}

func newLocalFileStat(path string, isDir bool, size uint64) (*FileStat, error) {
	urlStr := "file://" + filepath.ToSlash(path)
	typ := TypFile
	if isDir {
		typ = TypDir
		urlStr += "/"
		size = 0
	}
	u, err := urlz.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("failed to parse url for %s: %w", path, err)
	}
	return &FileStat{
		Typ:       typ,
		Url:       u,
		Size:      size,
		UpdatedAt: filez.GetUpdatedAt(path),
		CreatedAt: filez.GetCreatedAt(path),
	}, nil
}

type filePageCollector struct {
	baseDir  string
	pageSize int
	pager    func(page []*FileStat, nextCursor string) error
	page     []*FileStat
	stopped  bool
}

func newFilePageCollector(baseDir string, walker Walker) *filePageCollector {
	pageSize := walker.PageSize
	if pageSize <= 0 {
		pageSize = 1000
	}
	return &filePageCollector{
		baseDir:  baseDir,
		pageSize: pageSize,
		pager:    walker.Pager,
		page:     make([]*FileStat, 0, pageSize),
	}
}

func (c *filePageCollector) Add(stat *FileStat) error {
	if len(c.page) == c.pageSize {
		if err := c.flush(false); err != nil {
			return err
		}
	}
	c.page = append(c.page, stat)
	return nil
}

func (c *filePageCollector) flush(isEnd bool) error {
	if len(c.page) == 0 || c.stopped {
		return nil
	}
	var nextCursor string
	if !isEnd {
		lastPath := c.page[len(c.page)-1].Url.Path.String()
		rel, err := filepath.Rel(c.baseDir, lastPath)
		if err == nil {
			nextCursor = encodeCursor(filepath.ToSlash(rel))
		} else {
			nextCursor = encodeCursor(filepath.ToSlash(lastPath))
		}
	}
	pageToSend := c.page
	c.page = make([]*FileStat, 0, c.pageSize)
	err := c.pager(pageToSend, nextCursor)
	if errors.Is(err, ErrStop) {
		c.stopped = true
	}
	return err
}

func (c *filePageCollector) Finish() error {
	return c.flush(true)
}

// Lister implements real performant directory listing
func (ff *fileFs) Lister(ctx context.Context, prefix *urlz.Url, walker Walker, opts ListerOptions) error {
	if walker.Pager == nil {
		return nil
	}

	dirPath := filepath.Clean(prefix.Path.String())
	cursor := cleanCursor(dirPath, walker.StartCursor)

	entries, err := os.ReadDir(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("failed to read directory %s: %w", dirPath, err)
	}

	collector := newFilePageCollector(dirPath, walker)

	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context error during lister: %w", err)
		}

		name := entry.Name()
		if cursor != "" && name <= cursor {
			continue
		}

		path := filepath.Join(dirPath, name)
		info, err := entry.Info()
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("failed to get file info for %s: %w", path, err)
		}

		stat, err := newLocalFileStat(path, info.IsDir(), uint64(info.Size()))
		if err != nil {
			return err
		}

		omit := false
		var filterErr error
		if walker.Filter != nil {
			omit, filterErr = walker.Filter(stat)
		}

		if !omit {
			if err := collector.Add(stat); err != nil {
				if errors.Is(err, ErrStop) {
					return nil
				}
				return err
			}
		}

		if filterErr != nil {
			if errors.Is(filterErr, ErrStop) {
				return nil
			}
			if stat.Typ == TypDir && errors.Is(filterErr, ErrSkipDir) {
				continue
			}
			return filterErr
		}
	}

	if err := collector.Finish(); err != nil && !errors.Is(err, ErrStop) {
		return err
	}
	return nil
}

// Finder implements real performant recursive directory walking
func (ff *fileFs) Finder(ctx context.Context, prefix *urlz.Url, walker Walker, opts FinderOptions) error {
	if walker.Pager == nil {
		return nil
	}

	dirPath := filepath.Clean(prefix.Path.String())
	cursor := cleanCursor(dirPath, walker.StartCursor)

	collector := newFilePageCollector(dirPath, walker)

	err := filepath.WalkDir(dirPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context error during finder: %w", err)
		}

		if path == dirPath {
			return nil
		}

		relPath, err := filepath.Rel(dirPath, path)
		if err != nil {
			return fmt.Errorf("failed to get relative path for %s: %w", path, err)
		}
		relSlash := filepath.ToSlash(relPath)

		if cursor != "" && compareWalkOrder(relSlash, cursor) <= 0 {
			if d.IsDir() {
				if shouldSkipDir(relSlash, cursor) {
					return filepath.SkipDir
				}
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("failed to get file info for %s: %w", path, err)
		}

		isDir := d.IsDir()
		stat, err := newLocalFileStat(path, isDir, uint64(info.Size()))
		if err != nil {
			return err
		}

		omit := isDir
		var filterErr error
		if walker.Filter != nil {
			omit, filterErr = walker.Filter(stat)
		}

		if isDir && filterErr != nil && errors.Is(filterErr, ErrSkipDir) {
			return filepath.SkipDir
		}

		if isDir {
			if shouldSkipDir(relSlash, cursor) {
				return filepath.SkipDir
			}
		}

		if !omit {
			if err := collector.Add(stat); err != nil {
				if errors.Is(err, ErrStop) {
					return filepath.SkipAll
				}
				return err
			}
		}

		if filterErr != nil {
			if errors.Is(filterErr, ErrStop) {
				return filepath.SkipAll
			}
			return filterErr
		}
		return nil
	})

	if err != nil {
		if os.IsNotExist(err) || errors.Is(err, filepath.SkipAll) {
			return nil
		}
		return fmt.Errorf("failed to walk directory %s: %w", dirPath, err)
	}

	if err := collector.Finish(); err != nil && !errors.Is(err, ErrStop) {
		return err
	}
	return nil
}

func encodeCursor(rawCursor string) string {
	if rawCursor == "" {
		return ""
	}
	return enczb64.UrlEncode(rawCursor).String()
}

func decodeCursor(cursor string) string {
	if cursor == "" {
		return ""
	}
	decoded, err := enczb64.UrlDecode(cursor)
	if err == nil {
		return decoded.String()
	}
	return cursor
}

func cleanCursor(baseDir string, cursor string) string {
	if cursor == "" {
		return ""
	}
	cursor = decodeCursor(cursor)
	if strings.HasPrefix(cursor, "file://") {
		if u, err := urlz.Parse(cursor); err == nil {
			cursor = u.Path.String()
		} else {
			cursor = strings.TrimPrefix(cursor, "file://")
		}
	}
	cleanBase := filepath.Clean(baseDir)
	if filepath.IsAbs(cursor) {
		if rel, err := filepath.Rel(cleanBase, filepath.Clean(cursor)); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return strings.Trim(filepath.ToSlash(filepath.Clean(cursor)), "/")
}

func compareWalkOrder(pathA, pathB string) int {
	cleanA := strings.Trim(filepath.ToSlash(pathA), "/")
	cleanB := strings.Trim(filepath.ToSlash(pathB), "/")
	if cleanA == cleanB {
		return 0
	}
	if cleanA == "" {
		return -1
	}
	if cleanB == "" {
		return 1
	}
	partsA := strings.Split(cleanA, "/")
	partsB := strings.Split(cleanB, "/")
	minLen := len(partsA)
	if len(partsB) < minLen {
		minLen = len(partsB)
	}
	for i := 0; i < minLen; i++ {
		if partsA[i] != partsB[i] {
			if partsA[i] < partsB[i] {
				return -1
			}
			return 1
		}
	}
	if len(partsA) < len(partsB) {
		return -1
	} else if len(partsA) > len(partsB) {
		return 1
	}
	return 0
}

func shouldSkipDir(dirRelPath string, cursor string) bool {
	if cursor == "" {
		return false
	}
	dirClean := strings.Trim(filepath.ToSlash(dirRelPath), "/")
	cursorClean := strings.Trim(filepath.ToSlash(cursor), "/")
	if dirClean == "" || dirClean == "." || cursorClean == "" {
		return false
	}
	dirParts := strings.Split(dirClean, "/")
	cursorParts := strings.Split(cursorClean, "/")
	minLen := len(dirParts)
	if len(cursorParts) < minLen {
		minLen = len(cursorParts)
	}
	for i := 0; i < minLen; i++ {
		if dirParts[i] != cursorParts[i] {
			if dirParts[i] < cursorParts[i] {
				return true
			}
			return false
		}
	}
	return false
}

func (ff *fileFs) Sign(ctx context.Context, url *urlz.Url, opts SignOptions) (string, error) {
	return "", ErrUnsupportedOperation
}

func (ff *fileFs) Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts CopyOptions) error {
	srcPath := src.Path.String()
	destPath := dest.Path.String()

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("failed to open source file %s: %w", srcPath, err)
	}
	defer srcFile.Close()

	if err := filez.CreateParentDirs(destPath); err != nil {
		return fmt.Errorf("failed to create parent directories for destination %s: %w", destPath, err)
	}

	destFile, err := os.Create(destPath)
	if err != nil {
		return fmt.Errorf("failed to create destination file %s: %w", destPath, err)
	}
	defer destFile.Close()

	_, err = io.Copy(destFile, srcFile)
	if err != nil {
		return fmt.Errorf("failed to copy content from %s to %s: %w", srcPath, destPath, err)
	}

	return nil
}

func (ff *fileFs) RmTree(ctx context.Context, url *urlz.Url, opts RmTreeOptions) error {
	p := url.Path.String()
	return os.RemoveAll(p)
}

func (ff *fileFs) Move(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts MoveOptions) error {
	srcPath := src.Path.String()
	destPath := dest.Path.String()

	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("failed to stat source %s: %w", srcPath, err)
	}

	if srcInfo.IsDir() {
		return fmt.Errorf("cannot move directory %s: Move is only for files", srcPath)
	}

	if err := filez.CreateParentDirs(destPath); err != nil {
		return fmt.Errorf("failed to create parent directories for destination %s: %w", destPath, err)
	}

	return os.Rename(srcPath, destPath)
}
