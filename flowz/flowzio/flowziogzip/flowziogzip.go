package flowziogzip

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

// WriterDecorator returns a WriterDecorator that compresses streams using gzip.
func WriterDecorator() flowziospec.WriterDecorator {
	return func(w io.Writer) (io.WriteCloser, error) {
		gw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
		if err != nil {
			return nil, fmt.Errorf("gzip new writer failed: %w", err)
		}
		return gw, nil
	}
}

// ReaderDecorator returns a ReaderDecorator that decompresses gzip streams.
// An empty input stream is handled gracefully without returning an unexpected EOF.
func ReaderDecorator() flowziospec.ReaderDecorator {
	return func(r io.Reader) (io.Reader, error) {
		br := bufio.NewReader(r)
		_, err := br.Peek(1)
		if err == io.EOF {
			return bytes.NewReader(nil), nil
		}
		if err != nil {
			return nil, fmt.Errorf("peek failed: %w", err)
		}
		gr, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("gzip new reader failed: %w", err)
		}
		return gr, nil
	}
}

// NewDecorator constructs a Decorator with gzip compression and decompression.
func NewDecorator() *flowziospec.Decorator {
	return &flowziospec.Decorator{
		Writer: WriterDecorator(),
		Reader: ReaderDecorator(),
	}
}
