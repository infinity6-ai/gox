package flowztkdeserial

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadchunk"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
)

type splitDeserialState[T any] struct {
	currentReader *urlChunkReader
	currentStream flowziospec.StreamDecoder[T]
	currentUrl    *urlz.Url
	stashedChunk  *flowztkfszreadchunk.Chunk
}

func (s *splitDeserialState[T]) close() {
	if s.currentStream != nil {
		_ = s.currentStream.Close()
		s.currentStream = nil
	}
	s.currentReader = nil
	s.stashedChunk = nil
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

	return flowztktransform.New(in, flowztktransform.Options[flowztkfszreadchunk.Chunk, T, *splitDeserialState[T], any]{
		Name: name,
		BeginSplits: func(ctx context.Context, pipeState flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitDeserialState[T]]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[*splitDeserialState[T]]{
					ElementTotal: optionalz.Empty[int](),
					State:        &splitDeserialState[T]{},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[flowztkfszreadchunk.Chunk, *splitDeserialState[T], any], out []T) (int, error) {
			if err := ctx.Err(); err != nil {
				return 0, fmt.Errorf("deserial emit context: %w", err)
			}
			s := state.State

			written := 0
			for written < len(out) {
				if s.currentStream == nil {
					if s.stashedChunk == nil {
						var chunkBuf [1]flowztkfszreadchunk.Chunk
						n, err := state.Fetch(ctx, chunkBuf[:], 1)
						if err == io.EOF && n == 0 {
							if written > 0 {
								return written, nil
							}
							return 0, io.EOF
						}
						if err != nil && err != io.EOF {
							return written, fmt.Errorf("deserial fetch chunk: %w", err)
						}
						if n == 0 {
							continue
						}
						s.stashedChunk = &chunkBuf[0]
					}

					u := s.stashedChunk.Url
					deserializer, err := resolveDeserializer(ctx, u, opts)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(u, err)
							if handledErr == nil {
								s.stashedChunk, err = drainRemainingChunks(ctx, state.Fetch, u, s.stashedChunk)
								if err != nil {
									return written, fmt.Errorf("deserial drain chunks for %v: %w", u, err)
								}
								continue
							}
							return written, fmt.Errorf("resolve deserializer for %v: %w", u, handledErr)
						}
						return written, fmt.Errorf("resolve deserializer for %v: %w", u, err)
					}

					reader := &urlChunkReader{
						ctx:        ctx,
						fetch:      state.Fetch,
						url:        u,
						firstChunk: s.stashedChunk,
					}
					s.stashedChunk = nil

					stream, err := deserializer.Deserial(reader)
					if err != nil {
						if opts.OnError != nil {
							handledErr := opts.OnError(u, err)
							if handledErr == nil {
								if !reader.hitEOF {
									s.stashedChunk, err = drainRemainingChunks(ctx, state.Fetch, u, nil)
									if err != nil {
										return written, fmt.Errorf("deserial drain chunks for %v: %w", u, err)
									}
								} else {
									s.stashedChunk = reader.stashedNext
								}
								continue
							}
							return written, fmt.Errorf("deserial init %v: %w", u, handledErr)
						}
						return written, fmt.Errorf("deserial init %v: %w", u, err)
					}

					s.currentReader = reader
					s.currentStream = stream
					s.currentUrl = u
				}

				n, err := s.currentStream.Read(ctx, out[written:])
				if n > 0 {
					written += n
				}
				if err == io.EOF {
					_ = s.currentStream.Close()
					s.currentStream = nil
					s.stashedChunk = s.currentReader.stashedNext
					s.currentReader = nil
					continue
				}
				if err != nil {
					if opts.OnError != nil {
						handledErr := opts.OnError(s.currentUrl, err)
						if handledErr == nil {
							_ = s.currentStream.Close()
							s.currentStream = nil
							if !s.currentReader.hitEOF {
								s.stashedChunk, err = drainRemainingChunks(ctx, state.Fetch, s.currentUrl, nil)
								if err != nil {
									return written, fmt.Errorf("deserial drain chunks for %v: %w", s.currentUrl, err)
								}
							} else {
								s.stashedChunk = s.currentReader.stashedNext
							}
							s.currentReader = nil
							continue
						}
						return written, fmt.Errorf("deserial %v: %w", s.currentUrl, handledErr)
					}
					return written, fmt.Errorf("deserial %v: %w", s.currentUrl, err)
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
