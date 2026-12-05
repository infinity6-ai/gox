package linewriterz

import (
	"bytes"

	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/validation/checker"
)

type LineWriter struct {
	Max  int
	Line func(line *linez.Line) error
	buf  bytes.Buffer
}

func (l *LineWriter) Write(data []byte) (int, error) {
	if len(data) == 0 {
		return 0, nil
	}
	prevLen := l.buf.Len()
	_, err := l.buf.Write(data)
	errorz.Check(err)
	lf := bytes.IndexByte(data, 10)
	complete := lf >= 0
	if complete {
		lf = lf + prevLen
	} else {
		lf = l.buf.Len()
	}
	if lf >= l.Max {
		lf = l.Max
	}
	if complete || lf >= l.Max {
		err = l.send(lf, !complete)
	}
	return len(data), err
}

func (l *LineWriter) send(n int, incomplete bool) error {
	if n == 0 {
		return nil
	}
	lineBuf := make([]byte, n)
	read, err := l.buf.Read(lineBuf)
	errorz.Check(err)
	checker.Equal(n, read, "wrong")
	err = l.Line(&linez.Line{Line: string(lineBuf), Incomplete: incomplete})
	return err
}

func (l *LineWriter) Flush() error {
	return l.send(l.buf.Len(), true)
}

func (l *LineWriter) Close() error {
	return l.Close()
}
