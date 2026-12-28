package fsz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz/fszsignmethod"
)

var ErrUnknownScheme = errors.New("unknown scheme")
var ErrUnsupportedOperation = errors.New("unsupported operation")
var ErrStop = errors.New("Stop")
var ErrSkipDir = errors.New("SkipDir")
var ErrSkip = errors.New("Skip")

type FileStatType string

const (
	TypFile FileStatType = "file"
	TypDir  FileStatType = "dir"
)

type FileStat struct {
	Typ         FileStatType `json:"typ,omitempty"`
	Url         *urlz.Url    `json:"url"`
	ContentType string       `json:"content_type"`
	Md5         string       `json:"md5"`
	Size        uint64       `json:"size"`
	Etag        string       `json:"etag"`
	CreatedAt   *time.Time   `json:"created_at"`
	UpdatedAt   *time.Time   `json:"updated_at"`
}

type Walker struct {
	StartCursor string
	PageSize    int
	Pager       func(page []*FileStat, nextCursor string) error
}

type Paginator interface {
	Paginate(ctx context.Context, max int) ([]*FileStat, error)
	GetCursor() string
	SetCursor(cursor string)
}

type WalkOptions struct {
	Recursive bool
	PageSize  int
}

type WalkFunc func(stat *FileStat) error

type FsProvider interface {
	Stat(ctx context.Context, url *urlz.Url) (*FileStat, error)
	Upload(ctx context.Context, url *urlz.Url, headers http.Header, reader io.Reader) error
	Download(ctx context.Context, url *urlz.Url, callback func(found bool, headers http.Header, reader io.Reader) error) error
	Delete(ctx context.Context, url *urlz.Url) error

	Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url) error

	Lister(ctx context.Context, prefix *urlz.Url, walker Walker) error
	Finder(ctx context.Context, prefix *urlz.Url, walker Walker) error
	Walk(ctx context.Context, prefix *urlz.Url, opts WalkOptions, fn WalkFunc) error

	Sign(ctx context.Context, signMethod fszsignmethod.SignMethod, url *urlz.Url, duration time.Duration) (string, error)

	RmTree(ctx context.Context, url *urlz.Url) error
	Move(ctx context.Context, src *urlz.Url, dest *urlz.Url) error
}
