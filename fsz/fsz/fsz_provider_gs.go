package fsz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"cloud.google.com/go/storage"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/bucketz"
	"github.com/infinity6-ai/gox/fsz/fsz/fszsignmethod"
	"google.golang.org/api/iterator"
)

func providerGs() FsProvider {
	return &gsFs{}
}

type gsFs struct{}

func (gf *gsFs) openClient(ctx context.Context) (*storage.Client, error) {
	return storage.NewClient(ctx)
}

func (gf *gsFs) Stat(ctx context.Context, url *urlz.Url) (*FileStat, error) {
	client, err := gf.openClient(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to create gcs client: %w", err)
	}
	defer client.Close()

	bucket, object := bucketz.Url(url)

	attrs, err := client.Bucket(bucket.Get()).Object(object.String()).Attrs(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to get gcs object attrs for gs://%s/%s: %w", bucket, object, err)
	}

	return &FileStat{
		Url:         url,
		ContentType: attrs.ContentType,
		Md5:         string(attrs.MD5),
		Size:        uint64(attrs.Size),
		Etag:        attrs.Etag,
		CreatedAt:   &attrs.Created,
		UpdatedAt:   &attrs.Updated,
	}, nil
}

func (gf *gsFs) Upload(ctx context.Context, url *urlz.Url, headers http.Header, reader io.Reader) error {
	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create gcs client: %w", err)
	}
	defer client.Close()

	bucket, object := bucketz.Url(url)

	wc := client.Bucket(bucket.Get()).Object(object.String()).NewWriter(ctx)
	if _, err := io.Copy(wc, reader); err != nil {
		return fmt.Errorf("failed to upload to gs://%s/%s: %w", bucket, object, err)
	}
	if err := wc.Close(); err != nil {
		return fmt.Errorf("failed to close gcs writer for gs://%s/%s: %w", bucket, object, err)
	}

	return nil
}

func (gf *gsFs) Download(ctx context.Context, url *urlz.Url, callback func(found bool, headers http.Header, reader io.Reader) error) error {
	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create gcs client: %w", err)
	}
	defer client.Close()

	bucket, object := bucketz.Url(url)

	rc, err := client.Bucket(bucket.Get()).Object(object.String()).NewReader(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return callback(false, nil, nil)
	}
	if err != nil {
		return fmt.Errorf("failed to create gcs reader for gs://%s/%s: %w", bucket, object, err)
	}
	defer rc.Close()

	headers := make(http.Header)
	headers.Set("Content-Type", rc.Attrs.ContentType)

	return callback(true, headers, rc)
}

func (gf *gsFs) Delete(ctx context.Context, url *urlz.Url) error {
	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create gcs client: %w", err)
	}
	defer client.Close()

	bucket, object := bucketz.Url(url)

	err = client.Bucket(bucket.Get()).Object(object.String()).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	return err
}

func (gf *gsFs) Lister(ctx context.Context, prefix *urlz.Url, walker Walker) error {
	bucket := prefix.Host
	path := prefix.Path.ForceCurrent().SetEndingSlash(true).String()
	q := &storage.Query{Prefix: path, Delimiter: "/"}
	return gf.runGsWalker(ctx, bucket, q, false, walker)
}

func (gf *gsFs) Finder(ctx context.Context, prefix *urlz.Url, walker Walker) error {
	bucket := prefix.Host
	path := prefix.Path.ForceCurrent().SetEndingSlash(true).String()
	q := &storage.Query{Prefix: path}
	return gf.runGsWalker(ctx, bucket, q, true, walker)
}

func (gf *gsFs) runGsWalker(ctx context.Context, bucket string, q *storage.Query, isFind bool, walker Walker) error {
	if walker.Pager == nil {
		return nil
	}
	pageSize := walker.PageSize
	if pageSize <= 0 {
		pageSize = 1000
	}

	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to open gcs client: %w", err)
	}
	defer client.Close()

	cursor := walker.StartCursor
	it := client.Bucket(bucket).Objects(ctx, q)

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

		page := make([]*FileStat, 0, len(items))
		for _, attrs := range items {
			if attrs.Prefix != "" {
				if isFind {
					continue
				}

				prefixStr := attrs.Prefix
				if !strings.HasSuffix(prefixStr, "/") {
					prefixStr += "/"
				}

				u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, prefixStr))
				if err != nil {
					return fmt.Errorf("failed to parse prefix URL: %w", err)
				}

				page = append(page, &FileStat{
					Url: u,
				})

				continue
			}

			if strings.HasSuffix(attrs.Name, "/") {
				if isFind {
					continue
				}

				u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, attrs.Name))
				if err != nil {
					return fmt.Errorf("failed to parse directory object URL: %w", err)
				}

				page = append(page, &FileStat{
					Url: u,
				})

				continue
			}

			u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, attrs.Name))
			if err != nil {
				return fmt.Errorf("failed to parse object URL: %w", err)
			}

			page = append(page, &FileStat{
				Url:         u,
				ContentType: attrs.ContentType,
				Md5:         string(attrs.MD5),
				Size:        uint64(attrs.Size),
				Etag:        attrs.Etag,
				CreatedAt:   &attrs.Created,
				UpdatedAt:   &attrs.Updated,
			})
		}

		if len(page) > 0 {
			err = walker.Pager(page, nextToken)
			if err != nil {
				if errors.Is(err, ErrStop) {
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

func (gf *gsFs) Walk(ctx context.Context, prefix *urlz.Url, opts WalkOptions, fn WalkFunc) error {
	bucket := prefix.Host
	path := prefix.Path.ForceCurrent().SetEndingSlash(true).String()

	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to open gcs client: %w", err)
	}
	defer client.Close()

	if !opts.Recursive {
		q := &storage.Query{Prefix: path, Delimiter: "/"}
		it := client.Bucket(bucket).Objects(ctx, q)
		for {
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("context error during gcs walk: %w", err)
			}
			attrs, err := it.Next()
			if errors.Is(err, iterator.Done) {
				break
			}
			if err != nil {
				return fmt.Errorf("failed to retrieve from gcs: %w", err)
			}

			var stat *FileStat
			isDir := false

			if attrs.Prefix != "" {
				isDir = true
				prefixStr := attrs.Prefix
				if !strings.HasSuffix(prefixStr, "/") {
					prefixStr += "/"
				}
				u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, prefixStr))
				if err != nil {
					return fmt.Errorf("failed to parse prefix URL: %w", err)
				}
				stat = &FileStat{Url: u}
			} else {
				if strings.HasSuffix(attrs.Name, "/") {
					isDir = true
				}
				u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, attrs.Name))
				if err != nil {
					return fmt.Errorf("failed to parse object URL: %w", err)
				}
				stat = &FileStat{
					Url:         u,
					ContentType: attrs.ContentType,
					Md5:         string(attrs.MD5),
					Size:        uint64(attrs.Size),
					Etag:        attrs.Etag,
					CreatedAt:   &attrs.Created,
					UpdatedAt:   &attrs.Updated,
				}
				if isDir {
					stat.Size = 0
				}
			}

			err = fn(stat, isDir)
			if err != nil {
				if errors.Is(err, ErrStop) {
					return nil
				}
				if isDir && errors.Is(err, ErrSkipDir) {
					continue
				}
				return err
			}
		}
		return nil
	}

	// Recursive walk
	q := &storage.Query{Prefix: path}
	it := client.Bucket(bucket).Objects(ctx, q)
	var skippedPrefix string

	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context error during gcs walk: %w", err)
		}
		attrs, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to retrieve from gcs: %w", err)
		}

		if skippedPrefix != "" {
			if strings.HasPrefix(attrs.Name, skippedPrefix) {
				continue
			}
			skippedPrefix = ""
		}

		isDir := strings.HasSuffix(attrs.Name, "/")
		u, err := urlz.Parse(fmt.Sprintf("gs://%s/%s", bucket, attrs.Name))
		if err != nil {
			return fmt.Errorf("failed to parse object URL: %w", err)
		}

		stat := &FileStat{
			Url:         u,
			ContentType: attrs.ContentType,
			Md5:         string(attrs.MD5),
			Size:        uint64(attrs.Size),
			Etag:        attrs.Etag,
			CreatedAt:   &attrs.Created,
			UpdatedAt:   &attrs.Updated,
		}
		if isDir {
			stat.Size = 0
		}

		err = fn(stat, isDir)
		if err != nil {
			if errors.Is(err, ErrStop) {
				return nil
			}
			if isDir && errors.Is(err, ErrSkipDir) {
				skippedPrefix = attrs.Name
				continue
			}
			return err
		}
	}
	return nil
}

type SignOptions struct {
	Method      string
	Duration    time.Duration
	ContentType string
}

func gcssign(ctx context.Context, url *urlz.Url, opts *SignOptions) (string, error) {
	bucket, object := bucketz.Url(url)
	o := &storage.SignedURLOptions{
		Scheme:      storage.SigningSchemeV4,
		Method:      opts.Method,
		Expires:     time.Now().Add(opts.Duration),
		ContentType: opts.ContentType,
	}
	client, err := storage.NewClient(ctx)
	if err != nil {
		return "", fmt.Errorf("error creating gcs client: %w", err)
	}
	defer client.Close()
	ret, err := client.Bucket(bucket.Get()).SignedURL(object.String(), o)
	if err != nil {
		return "", fmt.Errorf("error signing url %s/%s: %w", bucket, object, err)
	}
	return ret, nil
}

func (gf *gsFs) Sign(ctx context.Context, signMethod fszsignmethod.SignMethod, url *urlz.Url, duration time.Duration) (string, error) {
	if !signMethod.Optional().IsPresent() {
		return "", fmt.Errorf("sign method is required")
	}
	return gcssign(ctx, url, &SignOptions{
		Method:   signMethod.Get(),
		Duration: duration,
	})
}

func (gf *gsFs) Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url) error {
	client, err := gf.openClient(ctx)
	if err != nil {
		return fmt.Errorf("failed to create gcs client: %w", err)
	}
	defer client.Close()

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

func (gf *gsFs) RmTree(ctx context.Context, url *urlz.Url) error {
	return ErrUnsupportedOperation
}

func (gf *gsFs) Move(ctx context.Context, src *urlz.Url, dest *urlz.Url) error {
	return ErrUnsupportedOperation
}
