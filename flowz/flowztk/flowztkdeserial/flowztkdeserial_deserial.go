package flowztkdeserial

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

type splitDeserialState[T any] struct {
	cancel  context.CancelFunc
	doneCh  chan struct{}
	itemCh  chan T
	errMu   sync.Mutex
	err     error
	started sync.Once
	closed  sync.Once
}

func newSplitDeserialState[T any](batchSize int) *splitDeserialState[T] {
	return &splitDeserialState[T]{
		itemCh: make(chan T, batchSize),
		doneCh: make(chan struct{}),
	}
}

func (s *splitDeserialState[T]) setErr(err error) {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

func (s *splitDeserialState[T]) getErr() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *splitDeserialState[T]) ensureStarted(ctx context.Context, fetch flowz.Fetch[flowztkfszreadchunk.Chunk], opts Options[T]) {
	s.started.Do(func() {
		baseCtx := context.WithoutCancel(ctx)
		splitCtx, cancel := context.WithCancel(baseCtx)
		s.cancel = cancel
		go s.run(splitCtx, fetch, opts)
	})
}

func (s *splitDeserialState[T]) close() {
	s.closed.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.doneCh != nil {
			// Fast-drain itemCh if worker is blocked on sending
			go func() {
				for range s.itemCh {
				}
			}()
			<-s.doneCh
		}
	})
}

func (s *splitDeserialState[T]) run(ctx context.Context, fetch flowz.Fetch[flowztkfszreadchunk.Chunk], opts Options[T]) {
	defer close(s.itemCh)
	defer close(s.doneCh)

	var stashedChunk *flowztkfszreadchunk.Chunk
	var chunkBuf [1]flowztkfszreadchunk.Chunk

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		if stashedChunk == nil {
			n, err := fetch(ctx, chunkBuf[:], 1)
			if err == io.EOF && n == 0 {
				return
			}
			if err != nil && err != io.EOF {
				s.setErr(fmt.Errorf("deserial fetch chunk: %w", err))
				return
			}
			if n == 0 {
				continue
			}
			stashedChunk = &chunkBuf[0]
		}

		u := stashedChunk.Url

		deserializer, err := resolveDeserializer(ctx, u, opts)
		if err != nil {
			if opts.OnError != nil {
				handledErr := opts.OnError(u, err)
				if handledErr == nil {
					stashedChunk, err = drainRemainingChunks(ctx, fetch, u, stashedChunk)
					if err != nil {
						s.setErr(fmt.Errorf("deserial drain chunks for %v: %w", u, err))
						return
					}
					continue
				}
				s.setErr(fmt.Errorf("resolve deserializer for %v: %w", u, handledErr))
				return
			}
			s.setErr(fmt.Errorf("resolve deserializer for %v: %w", u, err))
			return
		}

		reader := &urlChunkReader{
			ctx:        ctx,
			fetch:      fetch,
			url:        u,
			firstChunk: stashedChunk,
		}
		stashedChunk = nil

		sink := func(sinkCtx context.Context, values ...T) error {
			for _, val := range values {
				select {
				case <-sinkCtx.Done():
					return sinkCtx.Err()
				case <-ctx.Done():
					return ctx.Err()
				case s.itemCh <- val:
				}
			}
			return nil
		}

		err = deserializer.Deserial(ctx, reader, sink)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return
			}
			if opts.OnError != nil {
				handledErr := opts.OnError(u, err)
				if handledErr == nil {
					if !reader.hitEOF {
						stashedChunk, err = drainRemainingChunks(ctx, fetch, u, nil)
						if err != nil {
							s.setErr(fmt.Errorf("deserial drain chunks for %v: %w", u, err))
							return
						}
					} else {
						stashedChunk = reader.stashedNext
					}
					continue
				}
				s.setErr(fmt.Errorf("deserial %v: %w", u, handledErr))
				return
			}
			s.setErr(fmt.Errorf("deserial %v: %w", u, err))
			return
		}

		if !reader.hitEOF {
			stashedChunk, err = drainRemainingChunks(ctx, fetch, u, nil)
			if err != nil {
				s.setErr(fmt.Errorf("deserial drain chunks for %v: %w", u, err))
				return
			}
		} else {
			stashedChunk = reader.stashedNext
		}
	}
}

type urlChunkReader struct {
	ctx         context.Context
	fetch       flowz.Fetch[flowztkfszreadchunk.Chunk]
	url         *urlz.Url
	firstChunk  *flowztkfszreadchunk.Chunk
	currentData []byte
	hitEOF      bool
	stashedNext *flowztkfszreadchunk.Chunk
	chunkBuf    [1]flowztkfszreadchunk.Chunk
}

func (r *urlChunkReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.currentData) == 0 {
		if r.hitEOF {
			return 0, io.EOF
		}

		var c flowztkfszreadchunk.Chunk
		if r.firstChunk != nil {
			c = *r.firstChunk
			r.firstChunk = nil
		} else {
			n, err := r.fetch(r.ctx, r.chunkBuf[:], 1)
			if err == io.EOF && n == 0 {
				r.hitEOF = true
				return 0, io.EOF
			}
			if err != nil && err != io.EOF {
				return 0, fmt.Errorf("url chunk read: %w", err)
			}
			if n == 0 {
				continue
			}
			c = r.chunkBuf[0]
		}

		if r.url != nil && c.Url != nil && c.Url.String() != r.url.String() {
			r.stashedNext = &c
			r.hitEOF = true
			return 0, io.EOF
		}

		r.currentData = c.Data
		if c.IsLast {
			r.hitEOF = true
		}
	}

	n := copy(p, r.currentData)
	r.currentData = r.currentData[n:]
	return n, nil
}

func drainRemainingChunks(ctx context.Context, fetch flowz.Fetch[flowztkfszreadchunk.Chunk], currentUrl *urlz.Url, currentChunk *flowztkfszreadchunk.Chunk) (*flowztkfszreadchunk.Chunk, error) {
	if currentChunk != nil && currentChunk.IsLast {
		return nil, nil
	}
	var chunkBuf [1]flowztkfszreadchunk.Chunk
	for {
		n, err := fetch(ctx, chunkBuf[:], 1)
		if err == io.EOF && n == 0 {
			return nil, nil
		}
		if err != nil && err != io.EOF {
			return nil, fmt.Errorf("drain chunk: %w", err)
		}
		if n == 0 {
			continue
		}
		c := chunkBuf[0]
		if currentUrl != nil && c.Url != nil && c.Url.String() != currentUrl.String() {
			return &c, nil
		}
		if c.IsLast {
			return nil, nil
		}
	}
}

func resolveDeserializer[T any](ctx context.Context, u *urlz.Url, opts Options[T]) (*flowzio.Deserializer[T], error) {
	if opts.Resolver != nil {
		deserial, err := opts.Resolver(ctx, u)
		if err != nil {
			return nil, fmt.Errorf("custom resolver failed: %w", err)
		}
		if deserial == nil {
			return nil, fmt.Errorf("custom resolver returned nil deserializer")
		}
		return deserial, nil
	}

	if u == nil {
		return nil, fmt.Errorf("chunk url is nil and no resolver specified")
	}

	path := u.Path.String()
	if path == "" || path == "/" {
		path = u.String()
	}

	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("chunk url path is empty and no deserializer specified")
	}

	serial, err := flowzio.ByExt[T](nil, path)
	if err != nil {
		return nil, fmt.Errorf("resolve by extension for %q: %w", path, err)
	}
	if serial == nil || serial.Deserializer == nil {
		return nil, fmt.Errorf("no deserializer found for path %q", path)
	}
	return serial.Deserializer, nil
}

// New creates a Pipe that consumes raw byte Chunks, decodes them into typed elements T
// using flowzio deserializers, and lazily streams the elements downstream.
func New[T any](in flowz.Pipe[flowztkfszreadchunk.Chunk], opts Options[T]) flowz.Pipe[T] {
	name := opts.Name
	if name == "" {
		if in != nil {
			name = fmt.Sprintf("deserial(%s)", in.GetName())
		} else {
			name = "deserial"
		}
	}

	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 256
	}

	return flowztktransform.New(in, flowztktransform.Options[flowztkfszreadchunk.Chunk, T, *splitDeserialState[T], any]{
		Name: name,
		BeginSplits: func(ctx context.Context, pipeState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitDeserialState[T]]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[*splitDeserialState[T]]{
					ElementTotal: optionalz.Empty[int](),
					State:        newSplitDeserialState[T](batchSize),
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[flowztkfszreadchunk.Chunk, *splitDeserialState[T], any], out []T) (int, error) {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("deserial emit context: %w", err)
			}
			s := state.State
			s.ensureStarted(ctx, state.Fetch, opts)

			written := 0
			for written < len(out) {
				if written > 0 {
					select {
					case val, ok := <-s.itemCh:
						if ok {
							out[written] = val
							written++
							continue
						}
						if err := s.getErr(); err != nil {
							return written, err
						}
						return written, nil
					default:
						return written, nil
					}
				}

				select {
				case <-ctx.Done():
					return 0, fmt.Errorf("deserial emit context: %w", ctx.Err())
				case val, ok := <-s.itemCh:
					if ok {
						out[written] = val
						written++
						continue
					}
					if err := s.getErr(); err != nil {
						return 0, err
					}
					return 0, io.EOF
				}
			}
			return written, nil
		},
		CloseSplit: func(ctx context.Context, state flowztktransform.SplitState[flowztkfszreadchunk.Chunk, *splitDeserialState[T], any]) {
			if state.State != nil {
				state.State.close()
			}
		},
	})
}
