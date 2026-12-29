package flowztkfszreadchunk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztktransform"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

type splitChunkState struct {
	currentUrl    *urlz.Url
	currentReader io.ReadCloser
	chunkIndex    int
	byteOffset    int64
	pendingChunk  []byte
	pendingOffset int64
	pendingIndex  int
	hasPending    bool
	readerHitEOF  bool
}

func (s *splitChunkState) closeReader() {
	if s.currentReader != nil {
		_ = s.currentReader.Close()
		s.currentReader = nil
	}
}

const defaultChunkSize = 64 * 1024

// New reads a stream of *urlz.Url elements and lazily produces Chunk objects containing raw bytes.
func New(in flowz.Pipe[*urlz.Url], opts Options) flowz.Pipe[Chunk] {
	return Chunks(in, opts)
}

// Chunks reads a stream of *urlz.Url elements and lazily produces Chunk objects containing raw bytes.
func Chunks(in flowz.Pipe[*urlz.Url], opts Options) flowz.Pipe[Chunk] {
	chunkSize := opts.ChunkSize
	if chunkSize <= 0 {
		chunkSize = defaultChunkSize
	}

	readerFn := opts.Reader
	if readerFn == nil {
		readerFn = func(ctx context.Context, u *urlz.Url) (io.ReadCloser, http.Header, error) {
			return fsz.Read(ctx, u)
		}
	}

	openReader := func(ctx context.Context, u *urlz.Url) (io.ReadCloser, error) {
		dfz := deferz.New(ctx)
		defer dfz.Close()

		openRc, headers, err := readerFn(ctx, u)
		if err != nil {
			isNotFound := errors.Is(err, fsz.ErrNotFound) || errors.Is(err, os.ErrNotExist)
			if isNotFound && opts.OnLoad != nil {
				fallbackRc, loadErr := opts.OnLoad(ctx, u, headers, nil)
				if loadErr != nil {
					return nil, loadErr
				}
				if fallbackRc == nil {
					return nil, nil
				}
				return fallbackRc, nil
			}
			return nil, err
		}

		dfz.AddCloserS(openRc)

		if opts.OnLoad != nil {
			loadedRc, loadErr := opts.OnLoad(ctx, u, headers, openRc)
			if loadErr != nil {
				return nil, loadErr
			}
			if loadedRc == nil {
				return nil, nil
			}
			if loadedRc != openRc {
				dfz.Clean()
				dfz.AddCloserS(loadedRc)
			}
			openRc = loadedRc
		}

		dfz.Clean()
		return openRc, nil
	}

	return flowztktransform.New(in, flowztktransform.Options[*urlz.Url, Chunk, *splitChunkState, any]{
		Name: fmt.Sprintf("chunk(%s)", in.GetName()),
		BeginSplits: func(ctx context.Context, state flowztktransform.PipeState[any], in []flowz.SplitInfo, out []flowztktransform.SplitConfig[*splitChunkState]) (int, error) {
			for i := range out {
				out[i] = flowztktransform.SplitConfig[*splitChunkState]{
					State: &splitChunkState{},
				}
			}
			return len(out), nil
		},
		EmitElements: func(ctx context.Context, state flowztktransform.SplitState[*urlz.Url, *splitChunkState, any], out []Chunk) (int, error) {
			s := state.State
			if err := ctx.Err(); err != nil {
				s.closeReader()
				return 0, fmt.Errorf("chunk read context: %w", err)
			}

			written := 0
			for written < len(out) {
				if s.currentReader == nil && !s.hasPending {
					var inBuf [1]*urlz.Url
					n, err := state.Fetch(ctx, inBuf[:], 1)
					if err == io.EOF {
						if written > 0 {
							return written, nil
						}
						return 0, io.EOF
					}
					if err != nil {
						return written, fmt.Errorf("chunk url fetch: %w", err)
					}
					if n == 0 {
						continue
					}
					u := inBuf[0]
					if u == nil {
						continue
					}

					rc, err := openReader(ctx, u)
					if err != nil {
						if opts.OnError != nil {
							if err = opts.OnError(u, err); err == nil {
								continue
							}
						}
						return written, fmt.Errorf("chunk open %s: %w", u.String(), err)
					}
					if rc == nil {
						continue
					}

					s.currentUrl = u
					s.currentReader = rc
					s.chunkIndex = 0
					s.byteOffset = 0
					s.hasPending = false
					s.readerHitEOF = false
				}

				if !s.hasPending && !s.readerHitEOF {
					buf := make([]byte, chunkSize)
					n, err := io.ReadFull(s.currentReader, buf)
					if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
						s.closeReader()
						if opts.OnError != nil {
							if err = opts.OnError(s.currentUrl, err); err == nil {
								s.currentUrl = nil
								continue
							}
						}
						return written, fmt.Errorf("chunk read %s: %w", s.currentUrl.String(), err)
					}
					if n == 0 { // io.EOF immediately
						s.closeReader()
						s.currentUrl = nil
						continue
					}
					if errors.Is(err, io.ErrUnexpectedEOF) {
						s.closeReader()
						out[written] = Chunk{
							Url:    s.currentUrl,
							Data:   buf[:n],
							Index:  s.chunkIndex,
							Offset: s.byteOffset,
							IsLast: true,
						}
						written++
						s.currentUrl = nil
						continue
					}
					// read exactly chunkSize bytes
					s.pendingChunk = buf
					s.pendingOffset = s.byteOffset
					s.pendingIndex = s.chunkIndex
					s.hasPending = true
					s.byteOffset += int64(n)
					s.chunkIndex++
				}

				if s.hasPending {
					if s.readerHitEOF {
						out[written] = Chunk{
							Url:    s.currentUrl,
							Data:   s.pendingChunk,
							Index:  s.pendingIndex,
							Offset: s.pendingOffset,
							IsLast: true,
						}
						written++
						s.hasPending = false
						s.currentUrl = nil
						continue
					}

					nextBuf := make([]byte, chunkSize)
					n, err := io.ReadFull(s.currentReader, nextBuf)
					if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
						s.closeReader()
						if opts.OnError != nil {
							if err = opts.OnError(s.currentUrl, err); err == nil {
								s.hasPending = false
								s.currentUrl = nil
								continue
							}
						}
						return written, fmt.Errorf("chunk lookahead %s: %w", s.currentUrl.String(), err)
					}
					if n == 0 { // io.EOF
						s.closeReader()
						out[written] = Chunk{
							Url:    s.currentUrl,
							Data:   s.pendingChunk,
							Index:  s.pendingIndex,
							Offset: s.pendingOffset,
							IsLast: true,
						}
						written++
						s.hasPending = false
						s.currentUrl = nil
						continue
					}
					if errors.Is(err, io.ErrUnexpectedEOF) {
						s.closeReader()
						s.readerHitEOF = true
						out[written] = Chunk{
							Url:    s.currentUrl,
							Data:   s.pendingChunk,
							Index:  s.pendingIndex,
							Offset: s.pendingOffset,
							IsLast: false,
						}
						written++
						s.pendingChunk = nextBuf[:n]
						s.pendingOffset = s.byteOffset
						s.pendingIndex = s.chunkIndex
						s.byteOffset += int64(n)
						s.chunkIndex++
						continue
					}

					out[written] = Chunk{
						Url:    s.currentUrl,
						Data:   s.pendingChunk,
						Index:  s.pendingIndex,
						Offset: s.pendingOffset,
						IsLast: false,
					}
					written++
					s.pendingChunk = nextBuf
					s.pendingOffset = s.byteOffset
					s.pendingIndex = s.chunkIndex
					s.byteOffset += int64(n)
					s.chunkIndex++
				}
			}
			return written, nil
		},
		CloseSplit: func(ctx context.Context, state flowztktransform.SplitState[*urlz.Url, *splitChunkState, any]) {
			if state.State != nil {
				state.State.closeReader()
			}
		},
	})
}

// ChunksFromStat is a convenience wrapper that extracts URLs from *fsz.FileStat elements and streams Chunks.
func ChunksFromStat(in flowz.Pipe[*fsz.FileStat], opts Options) flowz.Pipe[Chunk] {
	urls := flowztkmap.Map(in, func(s *fsz.FileStat) *urlz.Url {
		if s == nil {
			return nil
		}
		return s.Url
	})
	return Chunks(urls, opts)
}

// Bytes transforms a Pipe of *urlz.Url into a stream of raw byte slices, omitting chunk metadata.
func Bytes(in flowz.Pipe[*urlz.Url], opts Options) flowz.Pipe[[]byte] {
	return flowztkmap.Map(Chunks(in, opts), func(c Chunk) []byte {
		return c.Data
	})
}

// BytesFromStat is a convenience wrapper that extracts URLs from *fsz.FileStat elements and streams raw byte slices.
func BytesFromStat(in flowz.Pipe[*fsz.FileStat], opts Options) flowz.Pipe[[]byte] {
	return flowztkmap.Map(ChunksFromStat(in, opts), func(c Chunk) []byte {
		return c.Data
	})
}
