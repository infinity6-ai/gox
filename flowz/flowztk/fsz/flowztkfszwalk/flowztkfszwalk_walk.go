package flowztkfszwalk

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/chanflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

type walkPipe struct {
	flowz.Pipe[*fsz.FileStat]
	cancel context.CancelFunc
	once   sync.Once
}

func (p *walkPipe) ReadSplits(ctx context.Context, dst []flowz.Split[*fsz.FileStat]) (int, error) {
	n, err := p.Pipe.ReadSplits(ctx, dst)
	if err != nil {
		p.once.Do(p.cancel)
	}
	return n, err
}

// Walk streams directory entries as FileStat elements into a flowz.Pipe[*fsz.FileStat].
func Walk(ctx context.Context, u *urlz.Url, opts Options) flowz.Pipe[*fsz.FileStat] {
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 100
	}
	bufSize := opts.BufferSize
	if bufSize <= 0 {
		bufSize = 256
	}

	walkCtx, cancel := context.WithCancel(ctx)
	ch := make(chan *fsz.FileStat, bufSize)

	go func() {
		defer close(ch)
		defer cancel()

		walkOpts := fsz.WalkOptions{
			Recursive: opts.Recursive,
		}

		_ = fsz.Walk(walkCtx, u, walkOpts, func(stat *fsz.FileStat) error {
			if walkCtx.Err() != nil {
				return fmt.Errorf("walk context error: %w", walkCtx.Err())
			}

			if opts.Filter != nil {
				err := opts.Filter(stat)
				if err != nil {
					if errors.Is(err, fsz.ErrSkip) {
						return nil
					}
					if stat.Typ == fsz.TypDir && errors.Is(err, fsz.ErrSkipDir) {
						return fsz.ErrSkipDir
					}
					if errors.Is(err, fsz.ErrStop) {
						return fsz.ErrStop
					}
					return err
				}
			}

			select {
			case <-walkCtx.Done():
				return fmt.Errorf("walk send context error: %w", walkCtx.Err())
			case ch <- stat:
				return nil
			}
		})
	}()

	pipeName := "fsz_walk"
	if u != nil {
		pipeName = fmt.Sprintf("fsz_walk[%s]", u.String())
	}

	innerPipe := chanflowz.FromChan(ch, chanflowz.FromOptions{
		Name:      pipeName,
		BatchSize: batchSize,
	})

	return &walkPipe{
		Pipe:   innerPipe,
		cancel: cancel,
	}
}
