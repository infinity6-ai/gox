package fsztmp

import (
	"context"
	"fmt"
	"os"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
)

// Dir creates a temporary directory and returns its file:// *urlz.Url.
// If args are provided, they are joined as subdirectories within a unique temp base.
func Dir(ctx context.Context, args ...string) (*urlz.Url, error) {
	baseDir := filez.CreateTempDir("fsztmp-dir")

	u, err := urlz.Parse("file://" + baseDir)
	if err != nil {
		return nil, fmt.Errorf("failed to parse temp dir url: %w", err)
	}

	if len(args) > 0 {
		u, err = u.JoinPathString(args...)
		if err != nil {
			return nil, fmt.Errorf("failed to join path arguments: %w", err)
		}
	}

	if !u.Path.HasEndingSlash() {
		cloned := u.Clone()
		cloned.Path = cloned.Path.SetEndingSlash(true)
		u = cloned
	}

	p := u.Path.String()
	if err := os.MkdirAll(p, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory %s: %w", p, err)
	}

	return u, nil
}

// MustDir is the panic-on-error version of Dir.
func MustDir(ctx context.Context, args ...string) *urlz.Url {
	u, err := Dir(ctx, args...)
	errorz.Check(err)
	return u
}

// File creates an empty temporary file and returns its file:// *urlz.Url.
// If args are provided, they are joined to specify subpaths and filename within a unique temp base.
func File(ctx context.Context, args ...string) (*urlz.Url, error) {
	if len(args) == 0 {
		filePath := filez.CreateTempFile("fsztmp-file", nil)
		u, err := urlz.Parse("file://" + filePath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse temp file url: %w", err)
		}
		return u, nil
	}

	baseDir := filez.CreateTempDir("fsztmp-file")

	u, err := urlz.Parse("file://" + baseDir)
	if err != nil {
		return nil, fmt.Errorf("failed to parse temp dir url: %w", err)
	}

	u, err = u.JoinPathString(args...)
	if err != nil {
		return nil, fmt.Errorf("failed to join path arguments: %w", err)
	}

	if u.Path.HasEndingSlash() {
		cloned := u.Clone()
		cloned.Path = cloned.Path.SetEndingSlash(false)
		u = cloned
	}

	p := u.Path.String()
	if err := filez.CreateParentDirs(p); err != nil {
		return nil, fmt.Errorf("failed to create parent directories for %s: %w", p, err)
	}

	f, err := os.OpenFile(p, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary file %s: %w", p, err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("failed to close temporary file %s: %w", p, err)
	}

	return u, nil
}

// MustFile is the panic-on-error version of File.
func MustFile(ctx context.Context, args ...string) *urlz.Url {
	u, err := File(ctx, args...)
	errorz.Check(err)
	return u
}
