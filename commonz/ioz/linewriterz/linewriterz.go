package linewriterz

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/validation/checker"
)

// DefaultMax is the default maximum byte size of a line fragment (64 KB).
const DefaultMax = 64 * 1024

// LineWriter buffers written data and emits lines or chunks to the OnLine callback.
type LineWriter struct {
	// Max is the maximum number of bytes allowed in a single line or line chunk.
	// If 0, DefaultMax (64 KB) is used.
	// If negative, no maximum length limit is enforced.
	Max int
	// OnLine is invoked whenever a full line or a line chunk is emitted.
	OnLine func(line *linez.Line) error
	// OnClose is optionally invoked when Close() is called, after flushing all remaining data.
	OnClose func() error
	buf     bytes.Buffer
}

func (l *LineWriter) max() int {
	if l.Max == 0 {
		return DefaultMax
	}
	if l.Max < 0 {
		return math.MaxInt
	}
	return l.Max
}

func (l *LineWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	_, err := l.buf.Write(data)
	errorz.Check(err)

	err = l.drain(false)
	if err != nil {
		return len(data), fmt.Errorf("failed to drain line buffer: %w", err)
	}
	return len(data), nil
}

func (l *LineWriter) drain(flush bool) error {
	max := l.max()
	for l.buf.Len() > 0 {
		bufBytes := l.buf.Bytes()
		idx := bytes.IndexByte(bufBytes, '\n')

		if idx >= 0 {
			contentLen := idx
			if contentLen > 0 && bufBytes[contentLen-1] == '\r' {
				contentLen--
			}
			if contentLen <= max {
				lineBuf := make([]byte, idx+1)
				read, err := l.buf.Read(lineBuf)
				errorz.Check(err)
				checker.Equal(idx+1, read, "failed to read full line from buffer")

				err = l.send(string(lineBuf[:contentLen]), false)
				if err != nil {
					return fmt.Errorf("failed to send complete line: %w", err)
				}
				continue
			}
		}

		if l.buf.Len() >= max {
			lineBuf := make([]byte, max)
			read, err := l.buf.Read(lineBuf)
			errorz.Check(err)
			checker.Equal(max, read, "failed to read max chunk from buffer")

			err = l.send(string(lineBuf), true)
			if err != nil {
				return fmt.Errorf("failed to send chunk line: %w", err)
			}
			continue
		}

		if flush {
			n := l.buf.Len()
			lineBuf := make([]byte, n)
			read, err := l.buf.Read(lineBuf)
			errorz.Check(err)
			checker.Equal(n, read, "failed to read flush chunk from buffer")

			content := strings.TrimSuffix(string(lineBuf), "\r")
			err = l.send(content, true)
			if err != nil {
				return fmt.Errorf("failed to send flushed line: %w", err)
			}
			continue
		}

		break
	}
	return nil
}

func (l *LineWriter) send(content string, incomplete bool) error {
	if l.OnLine == nil {
		return fmt.Errorf("onLine callback is nil")
	}
	err := l.OnLine(&linez.Line{Line: content, Incomplete: incomplete})
	if err != nil {
		return fmt.Errorf("onLine callback failed: %w", err)
	}
	return nil
}

// Flush emits any remaining buffered bytes as an incomplete line.
func (l *LineWriter) Flush() error {
	err := l.drain(true)
	if err != nil {
		return fmt.Errorf("failed to flush line buffer: %w", err)
	}
	return nil
}

// Close flushes any remaining buffered bytes and invokes OnClose if defined.
func (l *LineWriter) Close() error {
	err := l.Flush()
	if err != nil {
		return fmt.Errorf("failed to flush line buffer during close: %w", err)
	}
	if l.OnClose != nil {
		err = l.OnClose()
		if err != nil {
			return fmt.Errorf("onClose callback failed: %w", err)
		}
	}
	return nil
}
