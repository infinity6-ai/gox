package fsz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz/fszsignmethod"
)

var ErrUnknownScheme = errors.New("unknown scheme")
var ErrUnsupportedOperation = errors.New("unsupported operation")
var ErrStop = errors.New("Stop")
var ErrSkipDir = errors.New("SkipDir")
var ErrNotFound = errors.New("not found")

type FileStatType string

const (
	TypFile FileStatType = "file"
	TypDir  FileStatType = "dir"
)

type FileStat struct {
	Typ         FileStatType `json:"typ,omitempty"`
	Url         *urlz.Url    `json:"url"`
	ContentType string       `json:"content_type"`
	// Md5 is the standard base64-encoded MD5 checksum of the file content (matching GCS representation).
	Md5         string       `json:"md5"`
	Size        uint64       `json:"size"`
	Etag        string       `json:"etag"`
	CreatedAt   *time.Time   `json:"created_at"`
	UpdatedAt   *time.Time   `json:"updated_at"`
	Headers     http.Header  `json:"headers,omitempty"`
}

// ByteRange specifies an offset and optional length window for reading.
type ByteRange struct {
	Offset uint64
	Length optionalz.Optional[uint64]
}

type GetOptions struct {
	Range *ByteRange
}

type StatOptions struct{}

type DigestOptions struct{}

type UploadOptions struct {
	Headers     http.Header
	ContentType string
}

type WriteOptions struct {
	Headers     http.Header
	ContentType string
}

type DeleteOptions struct{}

type CopyOptions struct{}

type ListerOptions struct{}

type FinderOptions struct{}

type SignOptions struct {
	Method   fszsignmethod.SignMethod
	Duration time.Duration
}

type RmTreeOptions struct{}

type MoveOptions struct{}

type Walker struct {
	StartCursor string
	PageSize    int
	// Filter optionally controls item emission and subtree pruning.
	// - omit: if true, the item is not appended to the batch page.
	// - err: return nil to proceed, ErrSkipDir to skip descending into a directory, or ErrStop to halt traversal.
	Filter func(stat *FileStat) (omit bool, err error)
	Pager  func(page []*FileStat, nextCursor string) error
}

type Paginator interface {
	Paginate(ctx context.Context, max int) ([]*FileStat, error)
	GetCursor() string
	SetCursor(cursor string)
}

type FsProvider interface {
	Get(ctx context.Context, url *urlz.Url, opts GetOptions) (*FileStat, io.ReadCloser, error)
	Stat(ctx context.Context, url *urlz.Url, opts StatOptions) (*FileStat, error)
	Digest(ctx context.Context, stat *FileStat, opts DigestOptions) error
	Upload(ctx context.Context, url *urlz.Url, reader io.Reader, opts UploadOptions) error
	Write(ctx context.Context, url *urlz.Url, opts WriteOptions) (io.WriteCloser, error)
	Delete(ctx context.Context, url *urlz.Url, opts DeleteOptions) error

	Copy(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts CopyOptions) error

	Lister(ctx context.Context, prefix *urlz.Url, walker Walker, opts ListerOptions) error
	Finder(ctx context.Context, prefix *urlz.Url, walker Walker, opts FinderOptions) error

	Sign(ctx context.Context, url *urlz.Url, opts SignOptions) (string, error)

	RmTree(ctx context.Context, url *urlz.Url, opts RmTreeOptions) error
	Move(ctx context.Context, src *urlz.Url, dest *urlz.Url, opts MoveOptions) error
}
