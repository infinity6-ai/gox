package fsz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz/fszsignmethod"
)

var (
	providersMu sync.RWMutex
	providers   = map[string]FsProvider{
		"file": providerFile(),
		"gs":   NewProviderGs(GsOptions{}),
	}
)

// Register registers a filesystem provider globally for the given scheme.
func Register(scheme string, fs FsProvider) {
	providersMu.Lock()
	defer providersMu.Unlock()
	providers[scheme] = fs
}

// RegisterFS registers a filesystem provider scoped to the lifetime of the returned io.Closer.
func RegisterFS(ctx context.Context, scheme string, fs FsProvider) io.Closer {
	dfz := deferz.New(ctx)
	defer dfz.Close()

	providersMu.Lock()
	old, hasOld := providers[scheme]
	providers[scheme] = fs
	providersMu.Unlock()

	dfz.Add(func() {
		providersMu.Lock()
		defer providersMu.Unlock()
		if hasOld {
			providers[scheme] = old
		} else {
			delete(providers, scheme)
		}
	})

	return dfz.Detach()
}

func getProvider(scheme string) (FsProvider, error) {
	providersMu.RLock()
	prv, ok := providers[scheme]
	providersMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownScheme, scheme)
	}
	return prv, nil
}

func MustDelete(ctx context.Context, url *urlz.Url) {
	err := Delete(ctx, url)
	errorz.Check(err)
}

func MustDeleteWithOptions(ctx context.Context, url *urlz.Url, opts DeleteOptions) {
	err := DeleteWithOptions(ctx, url, opts)
	errorz.Check(err)
}

func Delete(ctx context.Context, url *urlz.Url) error {
	return DeleteWithOptions(ctx, url, DeleteOptions{})
}

func DeleteWithOptions(ctx context.Context, url *urlz.Url, opts DeleteOptions) error {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return err
	}
	return p.Delete(ctx, url, opts)
}

func MustUpload(ctx context.Context, url *urlz.Url, headers http.Header, reader io.Reader) {
	errorz.Check(Upload(ctx, url, headers, reader))
}

func MustUploadWithOptions(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions) {
	errorz.Check(UploadWithOptions(ctx, url, reader, opts))
}

func Upload(ctx context.Context, url *urlz.Url, headers http.Header, reader io.Reader) error {
	return UploadWithOptions(ctx, url, reader, UploadOptions{Headers: headers})
}

func UploadWithOptions(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions) error {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return err
	}
	return p.Upload(ctx, url, reader, opts)
}

func MustWrite(ctx context.Context, url *urlz.Url) io.WriteCloser {
	wc, err := Write(ctx, url)
	errorz.Check(err)
	return wc
}

func MustWriteWithOptions(ctx context.Context, url *urlz.Url, opts WriteOptions) io.WriteCloser {
	wc, err := WriteWithOptions(ctx, url, opts)
	errorz.Check(err)
	return wc
}

func Write(ctx context.Context, url *urlz.Url) (io.WriteCloser, error) {
	return WriteWithOptions(ctx, url, WriteOptions{})
}

func WriteWithOptions(ctx context.Context, url *urlz.Url, opts WriteOptions) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error during write: %w", err)
	}
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	wc, err := p.Write(ctx, url, opts)
	if err != nil {
		return nil, err
	}
	cwc := &contextWriteCloser{wc: wc, ctx: ctx}
	cwc.stop = context.AfterFunc(ctx, func() {
		_ = cwc.Close()
	})
	return cwc, nil
}

func Stat(ctx context.Context, url *urlz.Url) (*FileStat, error) {
	return StatWithOptions(ctx, url, StatOptions{})
}

func StatWithOptions(ctx context.Context, url *urlz.Url, opts StatOptions) (*FileStat, error) {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	return p.Stat(ctx, url, opts)
}

func MustDigest(ctx context.Context, stat *FileStat) {
	err := Digest(ctx, stat)
	errorz.Check(err)
}

func MustDigestWithOptions(ctx context.Context, stat *FileStat, opts DigestOptions) {
	err := DigestWithOptions(ctx, stat, opts)
	errorz.Check(err)
}

func Digest(ctx context.Context, stat *FileStat) error {
	return DigestWithOptions(ctx, stat, DigestOptions{})
}

func DigestWithOptions(ctx context.Context, stat *FileStat, opts DigestOptions) error {
	if stat == nil {
		return fmt.Errorf("stat cannot be nil")
	}
	if stat.Url == nil {
		return fmt.Errorf("stat.Url cannot be nil")
	}
	p, err := getProvider(stat.Url.Scheme)
	if err != nil {
		return fmt.Errorf("failed to get provider for scheme %s: %w", stat.Url.Scheme, err)
	}
	if err := p.Digest(ctx, stat, opts); err != nil {
		return fmt.Errorf("failed to digest %s: %w", stat.Url, err)
	}
	return nil
}

func MustDownload(ctx context.Context, url *urlz.Url, callback func(found bool, headers http.Header, reader io.Reader)) {
	err := Download(ctx, url, func(found bool, headers http.Header, reader io.Reader) error {
		callback(found, headers, reader)
		return nil
	})
	errorz.Check(err)
}

func Download(ctx context.Context, url *urlz.Url, callback func(found bool, headers http.Header, reader io.Reader) error) error {
	stat, rc, err := Get(ctx, url)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, ErrNotFound) {
		return callback(false, nil, nil)
	}
	if err != nil {
		return err
	}
	defer rc.Close()
	return callback(true, stat.Headers, rc)
}

func MustGet(ctx context.Context, url *urlz.Url) (*FileStat, io.ReadCloser) {
	stat, rc, err := Get(ctx, url)
	errorz.Check(err)
	return stat, rc
}

func MustGetWithOptions(ctx context.Context, url *urlz.Url, opts GetOptions) (*FileStat, io.ReadCloser) {
	stat, rc, err := GetWithOptions(ctx, url, opts)
	errorz.Check(err)
	return stat, rc
}

func Get(ctx context.Context, url *urlz.Url) (*FileStat, io.ReadCloser, error) {
	return GetWithOptions(ctx, url, GetOptions{})
}

func GetWithOptions(ctx context.Context, url *urlz.Url, opts GetOptions) (*FileStat, io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, nil, err
	}
	stat, rc, err := p.Get(ctx, url, opts)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = rc.Close()
	})
	return stat, &contextReadCloser{rc: rc, ctx: ctx, stop: stop}, nil
}

func MustRead(ctx context.Context, url *urlz.Url) (io.ReadCloser, http.Header) {
	rc, headers, err := Read(ctx, url)
	errorz.Check(err)
	return rc, headers
}

func Read(ctx context.Context, url *urlz.Url) (io.ReadCloser, http.Header, error) {
	stat, rc, err := Get(ctx, url)
	if err != nil {
		return nil, nil, err
	}
	return rc, stat.Headers, nil
}

type contextReadCloser struct {
	rc   io.ReadCloser
	ctx  context.Context
	stop func() bool
}

func (c *contextReadCloser) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.rc.Read(p)
}

func (c *contextReadCloser) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.rc.Close()
}

type contextWriteCloser struct {
	wc   io.WriteCloser
	ctx  context.Context
	stop func() bool
	once sync.Once
	err  error
}

func (c *contextWriteCloser) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, fmt.Errorf("context error during write: %w", err)
	}
	return c.wc.Write(p)
}

func (c *contextWriteCloser) Close() error {
	c.once.Do(func() {
		if c.stop != nil {
			c.stop()
		}
		c.err = c.wc.Close()
	})
	return c.err
}

type walkerPaginator struct {
	fn     func(ctx context.Context, url *urlz.Url, walker Walker) error
	url    *urlz.Url
	cursor string
	done   bool
	filter func(stat *FileStat) (omit bool, err error)
}

func (p *walkerPaginator) GetCursor() string {
	return p.cursor
}

func (p *walkerPaginator) SetCursor(cursor string) {
	p.cursor = cursor
	p.done = false
}

func (p *walkerPaginator) Paginate(ctx context.Context, max int) ([]*FileStat, error) {
	if max <= 0 || p.done {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error during paginate: %w", err)
	}

	var results []*FileStat
	called := false
	err := p.fn(ctx, p.url, Walker{
		StartCursor: p.cursor,
		PageSize:    max,
		Filter:      p.filter,
		Pager: func(page []*FileStat, nextCursor string) error {
			called = true
			results = page
			p.cursor = nextCursor
			if nextCursor == "" {
				p.done = true
			}
			return ErrStop
		},
	})
	if err != nil && !errors.Is(err, ErrStop) {
		return nil, err
	}
	if !called || p.cursor == "" {
		p.done = true
	}
	return results, nil
}

func Ls(ctx context.Context, url *urlz.Url) (Paginator, error) {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	return &walkerPaginator{
		fn:  func(ctx context.Context, u *urlz.Url, w Walker) error { return p.Lister(ctx, u, w, ListerOptions{}) },
		url: url,
	}, nil
}

func LsFilter(ctx context.Context, url *urlz.Url, filter func(stat *FileStat) (omit bool, err error)) (Paginator, error) {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	return &walkerPaginator{
		fn:     func(ctx context.Context, u *urlz.Url, w Walker) error { return p.Lister(ctx, u, w, ListerOptions{}) },
		url:    url,
		filter: filter,
	}, nil
}

func Find(ctx context.Context, url *urlz.Url) (Paginator, error) {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	return &walkerPaginator{
		fn:  func(ctx context.Context, u *urlz.Url, w Walker) error { return p.Finder(ctx, u, w, FinderOptions{}) },
		url: url,
	}, nil
}

func FindFilter(ctx context.Context, url *urlz.Url, filter func(stat *FileStat) (omit bool, err error)) (Paginator, error) {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return nil, err
	}
	return &walkerPaginator{
		fn:     func(ctx context.Context, u *urlz.Url, w Walker) error { return p.Finder(ctx, u, w, FinderOptions{}) },
		url:    url,
		filter: filter,
	}, nil
}

func Lister(ctx context.Context, url *urlz.Url, walker Walker) error {
	return ListerWithOptions(ctx, url, walker, ListerOptions{})
}

func ListerWithOptions(ctx context.Context, url *urlz.Url, walker Walker, opts ListerOptions) error {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return err
	}
	return p.Lister(ctx, url, walker, opts)
}

func Finder(ctx context.Context, url *urlz.Url, walker Walker) error {
	return FinderWithOptions(ctx, url, walker, FinderOptions{})
}

func FinderWithOptions(ctx context.Context, url *urlz.Url, walker Walker, opts FinderOptions) error {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return err
	}
	return p.Finder(ctx, url, walker, opts)
}

func Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url) error {
	return CopyWithOptions(ctx, src, dest, CopyOptions{})
}

func CopyWithOptions(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts CopyOptions) error {
	if src.Scheme != dest.Scheme {
		srcProvider, err := getProvider(src.Scheme)
		if err != nil {
			return err
		}
		destProvider, err := getProvider(dest.Scheme)
		if err != nil {
			return err
		}

		stat, rc, err := srcProvider.Get(ctx, src, GetOptions{})
		if err != nil {
			return err
		}
		defer rc.Close()

		return destProvider.Upload(ctx, dest, rc, UploadOptions{Headers: stat.Headers, ContentType: stat.ContentType})
	}

	prv, err := getProvider(src.Scheme)
	if err != nil {
		return err
	}
	return prv.Copy(ctx, src, dest, opts)
}

func MustSign(ctx context.Context, signMethod fszsignmethod.SignMethod, url *urlz.Url, duration time.Duration) string {
	ret, err := Sign(ctx, signMethod, url, duration)
	errorz.Check(err)
	return ret
}

func MustSignWithOptions(ctx context.Context, url *urlz.Url, opts SignOptions) string {
	ret, err := SignWithOptions(ctx, url, opts)
	errorz.Check(err)
	return ret
}

func Sign(ctx context.Context, signMethod fszsignmethod.SignMethod, url *urlz.Url, duration time.Duration) (string, error) {
	return SignWithOptions(ctx, url, SignOptions{Method: signMethod, Duration: duration})
}

func SignWithOptions(ctx context.Context, url *urlz.Url, opts SignOptions) (string, error) {
	prv, err := getProvider(url.Scheme)
	if err != nil {
		return "", err
	}
	return prv.Sign(ctx, url, opts)
}

func RmTree(ctx context.Context, url *urlz.Url) error {
	return RmTreeWithOptions(ctx, url, RmTreeOptions{})
}

func RmTreeWithOptions(ctx context.Context, url *urlz.Url, opts RmTreeOptions) error {
	p, err := getProvider(url.Scheme)
	if err != nil {
		return err
	}
	return p.RmTree(ctx, url, opts)
}

func Move(ctx context.Context, src *urlz.Url, dest *urlz.Url) error {
	return MoveWithOptions(ctx, src, dest, MoveOptions{})
}

func MoveWithOptions(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts MoveOptions) error {
	if src.Scheme != dest.Scheme {
		return fmt.Errorf("move between different schemes is not supported (%s -> %s)", src.Scheme, dest.Scheme)
	}
	p, err := getProvider(src.Scheme)
	if err != nil {
		return err
	}
	return p.Move(ctx, src, dest, opts)
}
