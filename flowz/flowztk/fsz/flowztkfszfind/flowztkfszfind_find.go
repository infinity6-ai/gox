package flowztkfszfind

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// Find streams recursively discovered directory entries as FileStat elements into a pure pull-based flowz.Pipe[*fsz.FileStat]
// executing directly on the caller stack without background goroutines or channel buffers.
func Find(ctx context.Context, u *urlz.Url, opts Options) flowz.Pipe[*fsz.FileStat] {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}

	var paginator fsz.Paginator
	var initErr error
	var once sync.Once

	getPaginator := func(ctx context.Context) (fsz.Paginator, error) {
		once.Do(func() {
			paginator, initErr = fsz.FindFilter(ctx, u, opts.Filter)
		})
		return paginator, initErr
	}

	pipeName := "fsz_find"
	if u != nil {
		pipeName = fmt.Sprintf("fsz_find[%s]", u.String())
	}

	return genflowz.New(genflowz.Options[*fsz.FileStat, any, any]{
		Name: pipeName,
		EmitElements: func(ctx context.Context, state genflowz.SplitState[any, any], out []*fsz.FileStat) (int, error) {
			p, err := getPaginator(ctx)
			if err != nil {
				return 0, err
			}

			max := min(len(out), batchSize)
			items, err := p.Paginate(ctx, max)
			if err != nil {
				return 0, err
			}

			if len(items) == 0 {
				return 0, io.EOF
			}

			n := copy(out, items)
			if len(items) < max {
				return n, io.EOF
			}
			return n, nil
		},
	})
}
