package fsz_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
)

type errWriteCloser struct {
	bytes.Buffer
	closeErr error
	writeErr error
}

func (e *errWriteCloser) Write(p []byte) (int, error) {
	if e.writeErr != nil {
		return 0, e.writeErr
	}
	return e.Buffer.Write(p)
}

func (e *errWriteCloser) Close() error {
	return e.closeErr
}

func TestUnitUploadFromWriter(t *testing.T) {
	u, err := urlz.Parse("file:///tmp/path.txt")
	require.NoError(t, err)

	ctx := context.Background()

	t.Run("Successful upload streams to writer", func(t *testing.T) {
		var buf bytes.Buffer
		mockWc := &errWriteCloser{}

		writeFn := func(ctx context.Context, targetUrl *urlz.Url, opts fsz.WriteOptions) (io.WriteCloser, error) {
			require.Equal(t, u.String(), targetUrl.String())
			require.Equal(t, "text/plain", opts.ContentType)
			return mockWc, nil
		}

		content := "stream content via UploadFromWriter"
		err := fsz.UploadFromWriter(ctx, u, strings.NewReader(content), fsz.UploadOptions{
			ContentType: "text/plain",
		}, writeFn)
		require.NoError(t, err)
		require.Equal(t, content, mockWc.String())
		_ = buf
	})

	t.Run("WriteFn error is propagated", func(t *testing.T) {
		expectedErr := errors.New("cannot open writer")
		writeFn := func(ctx context.Context, targetUrl *urlz.Url, opts fsz.WriteOptions) (io.WriteCloser, error) {
			return nil, expectedErr
		}

		err := fsz.UploadFromWriter(ctx, u, strings.NewReader("data"), fsz.UploadOptions{}, writeFn)
		require.Error(t, err)
		require.ErrorIs(t, err, expectedErr)
	})

	t.Run("Close error is propagated", func(t *testing.T) {
		closeErr := errors.New("commit failed on close")
		mockWc := &errWriteCloser{closeErr: closeErr}

		writeFn := func(ctx context.Context, targetUrl *urlz.Url, opts fsz.WriteOptions) (io.WriteCloser, error) {
			return mockWc, nil
		}

		err := fsz.UploadFromWriter(ctx, u, strings.NewReader("data"), fsz.UploadOptions{}, writeFn)
		require.Error(t, err)
		require.ErrorIs(t, err, closeErr)
	})

	t.Run("Context canceled before upload returns error", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		writeFn := func(ctx context.Context, targetUrl *urlz.Url, opts fsz.WriteOptions) (io.WriteCloser, error) {
			return &errWriteCloser{}, nil
		}

		err := fsz.UploadFromWriter(canceledCtx, u, strings.NewReader("data"), fsz.UploadOptions{}, writeFn)
		require.Error(t, err)
	})
}

func TestUnitWriterFromUpload(t *testing.T) {
	u, err := urlz.Parse("file:///tmp/path.txt")
	require.NoError(t, err)

	ctx := context.Background()

	t.Run("Successful write bridges to upload reader", func(t *testing.T) {
		var received bytes.Buffer
		uploadFn := func(ctx context.Context, targetUrl *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
			require.Equal(t, u.String(), targetUrl.String())
			require.Equal(t, "application/json", opts.ContentType)
			_, err := io.Copy(&received, reader)
			return err
		}

		wc, err := fsz.WriterFromUpload(ctx, u, fsz.WriteOptions{
			ContentType: "application/json",
		}, uploadFn)
		require.NoError(t, err)
		require.NotNil(t, wc)

		_, err = wc.Write([]byte("chunk 1; "))
		require.NoError(t, err)
		_, err = wc.Write([]byte("chunk 2"))
		require.NoError(t, err)

		require.NoError(t, wc.Close())
		require.Equal(t, "chunk 1; chunk 2", received.String())
	})

	t.Run("Upload error is caught on close", func(t *testing.T) {
		uploadErr := errors.New("network upload failed")
		uploadFn := func(ctx context.Context, targetUrl *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
			_, _ = io.ReadAll(reader)
			return uploadErr
		}

		wc, err := fsz.WriterFromUpload(ctx, u, fsz.WriteOptions{}, uploadFn)
		require.NoError(t, err)

		_, err = wc.Write([]byte("some data"))
		require.NoError(t, err)

		err = wc.Close()
		require.Error(t, err)
		require.ErrorIs(t, err, uploadErr)
	})

	t.Run("Early upload error fails subsequent writes", func(t *testing.T) {
		earlyErr := fmt.Errorf("bad credentials")
		uploadFn := func(ctx context.Context, targetUrl *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
			return earlyErr
		}

		wc, err := fsz.WriterFromUpload(ctx, u, fsz.WriteOptions{}, uploadFn)
		require.NoError(t, err)

		// Wait briefly or write until pipe detects closure
		for i := 0; i < 100; i++ {
			_, err = wc.Write([]byte("writing data"))
			if err != nil {
				break
			}
		}
		require.Error(t, err)

		closeErr := wc.Close()
		require.Error(t, closeErr)
	})

	t.Run("Pre-canceled context returns error immediately", func(t *testing.T) {
		canceledCtx, cancel := context.WithCancel(context.Background())
		cancel()

		uploadFn := func(ctx context.Context, targetUrl *urlz.Url, reader io.Reader, opts fsz.UploadOptions) error {
			return nil
		}

		wc, err := fsz.WriterFromUpload(canceledCtx, u, fsz.WriteOptions{}, uploadFn)
		require.Error(t, err)
		require.Nil(t, wc)
	})
}
