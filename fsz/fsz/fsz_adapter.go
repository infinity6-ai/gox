package fsz

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/urlz"
)

// UploadFromWriter implements Upload by opening an io.WriteCloser via writeFn,
// streaming data from reader to the writer, and closing it.
func UploadFromWriter(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions, writeFn func(ctx context.Context, url *urlz.Url, opts WriteOptions) (io.WriteCloser, error)) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context error before upload: %w", err)
	}
	wc, err := writeFn(ctx, url, WriteOptions{
		Headers:     opts.Headers,
		ContentType: opts.ContentType,
	})
	if err != nil {
		return fmt.Errorf("failed to open writer for %s: %w", url, err)
	}

	closed := false
	defer func() {
		if !closed {
			_ = wc.Close()
		}
	}()

	if _, err := io.Copy(wc, reader); err != nil {
		return fmt.Errorf("failed to upload to %s: %w", url, err)
	}
	closed = true
	if err := wc.Close(); err != nil {
		return fmt.Errorf("failed to close writer for %s: %w", url, err)
	}
	return nil
}

// WriterFromUpload implements Write by bridging an io.Pipe to uploadFn in a background goroutine.
func WriterFromUpload(ctx context.Context, url *urlz.Url, opts WriteOptions, uploadFn func(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions) error) (io.WriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("context error before write: %w", err)
	}

	pr, pw := io.Pipe()
	pwc := &pipeWriteCloser{
		pw:   pw,
		done: make(chan error, 1),
	}

	pwc.stop = context.AfterFunc(ctx, func() {
		_ = pw.CloseWithError(ctx.Err())
		_ = pr.CloseWithError(ctx.Err())
	})

	go func() {
		err := uploadFn(ctx, url, pr, UploadOptions{
			Headers:     opts.Headers,
			ContentType: opts.ContentType,
		})
		if err != nil {
			_ = pr.CloseWithError(err)
		} else {
			_ = pr.Close()
		}
		pwc.done <- err
	}()

	return pwc, nil
}

type pipeWriteCloser struct {
	pw   *io.PipeWriter
	done chan error
	stop func() bool
	once sync.Once
	err  error
}

func (p *pipeWriteCloser) Write(b []byte) (int, error) {
	return p.pw.Write(b)
}

func (p *pipeWriteCloser) Close() error {
	p.once.Do(func() {
		if p.stop != nil {
			p.stop()
		}
		closeErr := p.pw.Close()
		uploadErr := <-p.done
		if uploadErr != nil {
			p.err = uploadErr
		} else {
			p.err = closeErr
		}
	})
	return p.err
}
