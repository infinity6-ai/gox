package gs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"cloud.google.com/go/storage"
	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/bucketz"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
)

type Options struct {
	Client        *storage.Client
	ClientOptions []option.ClientOption
}

func New(opts Options) fsz.FsProvider {
	return &gsFs{options: opts}
}

type gsFs struct {
	options Options
}

type gsReadCloser struct {
	io.ReadCloser
	cleanup func()
}

func (r *gsReadCloser) Close() error {
	err := r.ReadCloser.Close()
	r.cleanup()
	return err
}

func (gf *gsFs) openClient(ctx context.Context) (*storage.Client, func(), error) {
	if gf.options.Client != nil {
		return gf.options.Client, func() {}, nil
	}
	var client *storage.Client
	var err error
	if len(gf.options.ClientOptions) > 0 {
		client, err = storage.NewClient(ctx, gf.options.ClientOptions...)
	} else {
		client, err = storage.NewClient(ctx)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create gcs client: %w", err)
	}
	return client, func() { _ = client.Close() }, nil
}

func (gf *gsFs) Stat(ctx context.Context, url *urlz.Url, opts fsz.StatOptions) (*fsz.FileStat, error) {
	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	bucket, object := bucketz.Url(url)

	attrs, err := client.Bucket(bucket.Get()).Object(object.String()).Attrs(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get gcs object attrs for gs://%s/%s: %w", bucket, object, err)
	}

	isDir := strings.HasSuffix(attrs.Name, "/")
	typ := fsz.TypFile
	size := uint64(attrs.Size)
	statUrl := url
	if isDir {
		typ = fsz.TypDir
		size = 0
		if !statUrl.Path.HasEndingSlash() {
			cloned := statUrl.Clone()
			cloned.Path = cloned.Path.SetEndingSlash(true)
			statUrl = cloned
		}
	}

	headers := make(http.Header)
	headers.Set("Content-Type", attrs.ContentType)

	return &fsz.FileStat{
		Typ:         typ,
		Url:         statUrl,
		ContentType: attrs.ContentType,
		Md5:         string(attrs.MD5),
		Size:        size,
		Etag:        attrs.Etag,
		CreatedAt:   &attrs.Created,
		UpdatedAt:   &attrs.Updated,
		Headers:     headers,
	}, nil
}

func (gf *gsFs) Upload(ctx context.Context, url *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	bucket, object := bucketz.Url(url)

	wc := client.Bucket(bucket.Get()).Object(object.String()).NewWriter(ctx)
	if opts.ContentType != "" {
		wc.ContentType = opts.ContentType
	} else if ct := opts.Headers.Get("Content-Type"); ct != "" {
		wc.ContentType = ct
	}
	if _, err := io.Copy(wc, reader); err != nil {
		return fmt.Errorf("failed to upload to gs://%s/%s: %w", bucket, object, err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("failed to close gcs writer for gs://%s/%s: %w", bucket, object, err)
	}

	return nil
}

func (gf *gsFs) Get(ctx context.Context, url *urlz.Url, opts fsz.GetOptions) (*fsz.FileStat, io.ReadCloser, error) {
	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return nil, nil, err
	}

	dfz := deferz.New(ctx)
	defer dfz.Close()
	dfz.Add(cleanup)

	bucket, object := bucketz.Url(url)

	if opts.Range != nil {
		if limit, ok := opts.Range.Length.Get(); ok && limit == 0 {
			return &fsz.FileStat{
				Typ:     fsz.TypFile,
				Url:     url,
				Headers: make(http.Header),
			}, io.NopCloser(bytes.NewReader(nil)), nil
		}
	}

	var rc *storage.Reader
	if opts.Range != nil {
		offset := int64(opts.Range.Offset)
		length := int64(-1)
		if limit, ok := opts.Range.Length.Get(); ok {
			length = int64(limit)
		}
		rc, err = client.Bucket(bucket.Get()).Object(object.String()).NewRangeReader(ctx, offset, length)
	} else {
		rc, err = client.Bucket(bucket.Get()).Object(object.String()).NewReader(ctx)
	}

	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, nil, fmt.Errorf("%w: %w: %s", fsz.ErrNotFound, os.ErrNotExist, url.String())
	}
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create gcs reader for gs://%s/%s: %w", bucket, object, err)
	}

	headers := make(http.Header)
	headers.Set("Content-Type", rc.Attrs.ContentType)

	stat := &fsz.FileStat{
		Typ:         fsz.TypFile,
		Url:         url,
		ContentType: rc.Attrs.ContentType,
		Size:        uint64(rc.Attrs.Size),
		UpdatedAt:   &rc.Attrs.LastModified,
		Headers:     headers,
	}

	dfz.Detach()
	return stat, &gsReadCloser{ReadCloser: rc, cleanup: cleanup}, nil
}

func (gf *gsFs) Delete(ctx context.Context, url *urlz.Url, opts fsz.DeleteOptions) error {
	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	bucket, object := bucketz.Url(url)

	err = client.Bucket(bucket.Get()).Object(object.String()).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("failed to delete object gs://%s/%s: %w", bucket, object, err)
	}
	return nil
}

func (gf *gsFs) Lister(ctx context.Context, prefix *urlz.Url, walker fsz.Walker, opts fsz.ListerOptions) error {
	bucket := prefix.Host
	path := prefix.Path.ForceCurrent().SetEndingSlash(true).String()
	q := &storage.Query{Prefix: path, Delimiter: "/"}
	return gf.runGsWalker(ctx, bucket, q, false, walker)
}

func (gf *gsFs) Finder(ctx context.Context, prefix *urlz.Url, walker fsz.Walker, opts fsz.FinderOptions) error {
	bucket := prefix.Host
	path := prefix.Path.ForceCurrent().SetEndingSlash(true).String()
	q := &storage.Query{Prefix: path}
	return gf.runGsWalker(ctx, bucket, q, true, walker)
}

func newGsFileStat(bucket string, attrs *storage.ObjectAttrs) (*fsz.FileStat, error) {
	if attrs.Prefix != "" {
		prefixStr := attrs.Prefix
		if !strings.HasSuffix(prefixStr, "/") {
			prefixStr += "/"
		}
		u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, prefixStr))
		if err != nil {
			return nil, fmt.Errorf("failed to parse prefix URL: %w", err)
		}
		return &fsz.FileStat{
			Typ: fsz.TypDir,
			Url: u,
		}, nil
	}

	isDir := strings.HasSuffix(attrs.Name, "/")
	u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, attrs.Name))
	if err != nil {
		return nil, fmt.Errorf("failed to parse object URL: %w", err)
	}

	typ := fsz.TypFile
	size := uint64(attrs.Size)
	if isDir {
		typ = fsz.TypDir
		size = 0
	}

	stat := &fsz.FileStat{
		Typ:         typ,
		Url:         u,
		ContentType: attrs.ContentType,
		Md5:         string(attrs.MD5),
		Size:        size,
		Etag:        attrs.Etag,
		CreatedAt:   &attrs.Created,
		UpdatedAt:   &attrs.Updated,
	}
	return stat, nil
}

func (gf *gsFs) runGsWalker(ctx context.Context, bucket string, q *storage.Query, isFind bool, walker fsz.Walker) error {
	if walker.Pager == nil {
		return nil
	}
	pageSize := walker.PageSize
	if pageSize <= 0 {
		pageSize = 1000
	}

	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	cursor := walker.StartCursor
	it := client.Bucket(bucket).Objects(ctx, q)
	var skippedPrefix string

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context error during gcs walk: %w", err)
		}

		pager := iterator.NewPager(it, pageSize, cursor)
		var items []*storage.ObjectAttrs
		nextToken, err := pager.NextPage(&items)
		if err != nil {
			return fmt.Errorf("failed to retrieve next page from gcs: %w", err)
		}

		page := make([]*fsz.FileStat, 0, len(items))
		for _, attrs := range items {
			if skippedPrefix != "" {
				if strings.HasPrefix(attrs.Name, skippedPrefix) {
					continue
				}
				skippedPrefix = ""
			}

			stat, err := newGsFileStat(bucket, attrs)
			if err != nil {
				return err
			}

			omit := isFind && stat.Typ == fsz.TypDir
			var filterErr error
			if walker.Filter != nil {
				omit, filterErr = walker.Filter(stat)
			}

			if isFind && stat.Typ == fsz.TypDir && filterErr != nil && errors.Is(filterErr, fsz.ErrSkipDir) {
				skippedPrefix = attrs.Name
			}

			if !omit {
				page = append(page, stat)
			}

			if filterErr != nil {
				if errors.Is(filterErr, fsz.ErrStop) {
					if len(page) > 0 {
						_ = walker.Pager(page, "")
					}
					return nil
				}
				if isFind && stat.Typ == fsz.TypDir && errors.Is(filterErr, fsz.ErrSkipDir) {
					continue
				}
				return filterErr
			}
		}

		if len(page) > 0 {
			err = walker.Pager(page, nextToken)
			if err != nil {
				if errors.Is(err, fsz.ErrStop) {
					return nil
				}
				return err
			}
		}

		if nextToken == "" {
			break
		}
		cursor = nextToken
	}

	return nil
}

func (gf *gsFs) Sign(ctx context.Context, url *urlz.Url, opts fsz.SignOptions) (string, error) {
	if !opts.Method.Optional().IsPresent() {
		return "", fmt.Errorf("sign method is required")
	}

	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return "", err
	}
	defer cleanup()

	bucket, object := bucketz.Url(url)
	o := &storage.SignedURLOptions{
		Scheme:  storage.SigningSchemeV4,
		Method:  opts.Method.Get(),
		Expires: time.Now().Add(opts.Duration),
	}

	ret, err := client.Bucket(bucket.Get()).SignedURL(object.String(), o)
	if err != nil {
		return "", fmt.Errorf("error signing url %s/%s: %w", bucket, object, err)
	}
	return ret, nil
}

func (gf *gsFs) Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts fsz.CopyOptions) error {
	client, cleanup, err := gf.openClient(ctx)
	if err != nil {
		return err
	}
	defer cleanup()

	srcBucket := src.Host
	srcObject := strings.TrimPrefix(src.Path.String(), "/")
	destBucket := dest.Host
	destObject := strings.TrimPrefix(dest.Path.String(), "/")

	srcHandle := client.Bucket(srcBucket).Object(srcObject)
	destHandle := client.Bucket(destBucket).Object(destObject)

	copier := destHandle.CopierFrom(srcHandle)
	if _, err := copier.Run(ctx); err != nil {
		return fmt.Errorf("failed to copy from gs://%s/%s to gs://%s/%s: %w", srcBucket, srcObject, destBucket, destObject, err)
	}

	return nil
}

func (gf *gsFs) RmTree(ctx context.Context, url *urlz.Url, opts fsz.RmTreeOptions) error {
	return fsz.ErrUnsupportedOperation
}

func (gf *gsFs) Move(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts fsz.MoveOptions) error {
	return fsz.ErrUnsupportedOperation
}
