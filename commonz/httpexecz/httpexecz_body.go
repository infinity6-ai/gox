package httpexecz

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

func formatExecError(command string, waitErr error, stderrStr string, tracePath string, ctxErr error) error {
	var traceInfo string
	if tracePath != "" {
		traceInfo = fmt.Sprintf(" (trace: %s)", tracePath)
	}

	stderrStr = strings.TrimSpace(stderrStr)

	if ctxErr != nil {
		if stderrStr != "" {
			return fmt.Errorf("httpexecz: %s (%w): %s (exit: %v)%s", command, ctxErr, stderrStr, waitErr, traceInfo)
		}
		return fmt.Errorf("httpexecz: %s (%w)%s: %v", command, ctxErr, traceInfo, waitErr)
	}

	if stderrStr != "" {
		return fmt.Errorf("httpexecz: %s: %s (exit: %v)%s", command, stderrStr, waitErr, traceInfo)
	}
	if waitErr != nil {
		return fmt.Errorf("httpexecz: %s failed (%v)%s", command, waitErr, traceInfo)
	}
	return fmt.Errorf("httpexecz: %s failed%s", command, traceInfo)
}

func normalizeHTTP2StatusLine(r *bufio.Reader) *bufio.Reader {
	peek, err := r.Peek(7)
	if err == nil && string(peek) == "HTTP/2 " {
		_, _ = r.Discard(7)
		return bufio.NewReader(io.MultiReader(strings.NewReader("HTTP/2.0 "), r))
	}
	return r
}

type boundedBuffer struct {
	maxBytes int
	buf      bytes.Buffer
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.maxBytes - b.buf.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		b.buf.WriteString("\n... [stderr truncated]")
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) String() string {
	return b.buf.String()
}

type fileResponseBody struct {
	body      io.ReadCloser
	file      *os.File
	closeOnce sync.Once
	closeErr  error
}

func (b *fileResponseBody) Read(p []byte) (int, error) {
	return b.body.Read(p)
}

func (b *fileResponseBody) Close() error {
	b.closeOnce.Do(func() {
		var errs []string
		if err := b.body.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("body close: %v", err))
		}
		if err := b.file.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("file close: %v", err))
		}
		if len(errs) > 0 {
			b.closeErr = fmt.Errorf("httpexecz: failed to close response: %s", strings.Join(errs, "; "))
		}
	})
	return b.closeErr
}
