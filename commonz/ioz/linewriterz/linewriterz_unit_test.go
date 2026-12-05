package linewriterz_test

import (
	"errors"
	"testing"

	"github.com/infinity6-ai/gox/commonz/constraintz/linez"
	"github.com/infinity6-ai/gox/commonz/ioz/linewriterz"
	"github.com/stretchr/testify/require"
)

func TestUnitLineWriter(t *testing.T) {
	type testScenario struct {
		max          int
		writes       []string
		flush        bool
		close        bool
		doubleClose  bool
		writeAfter   string
		flushAfter   bool
		want         []linez.Line
		lineErr      error
		closeErr     error
		writeErr     string
		flushErr     string
		postCloseErr string
		nilCb        bool
		withClose    bool
		wantCloseCnt int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var got []linez.Line
		closeCount := 0

		w := &linewriterz.LineWriter{
			Max: s.max,
		}

		if !s.nilCb {
			w.OnLine = func(line *linez.Line) error {
				got = append(got, *line)
				return s.lineErr
			}
		}

		if s.withClose {
			w.OnClose = func() error {
				closeCount++
				return s.closeErr
			}
		}

		for _, data := range s.writes {
			n, err := w.Write([]byte(data))
			if s.writeErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), s.writeErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, len(data), n)
		}

		if s.flush {
			err := w.Flush()
			if s.flushErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), s.flushErr)
				return
			}
			require.NoError(t, err)
		}

		if s.close {
			err := w.Close()
			if s.flushErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), s.flushErr)
				return
			}
			require.NoError(t, err)
		}

		if s.doubleClose {
			err := w.Close()
			require.NoError(t, err)
		}

		if s.writeAfter != "" {
			_, err := w.Write([]byte(s.writeAfter))
			require.Error(t, err)
			require.Contains(t, err.Error(), s.postCloseErr)
		}

		if s.flushAfter {
			err := w.Flush()
			require.Error(t, err)
			require.Contains(t, err.Error(), s.postCloseErr)
		}

		if s.withClose {
			require.Equal(t, s.wantCloseCnt, closeCount)
		}

		if len(s.want) == 0 {
			require.Empty(t, got)
		} else {
			require.Equal(t, s.want, got)
		}
	}

	t.Run("Valid complete line", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"hello\n"},
			want: []linez.Line{
				{Line: "hello", Incomplete: false},
			},
		})
	})

	t.Run("Valid complete line with CRLF", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"hello\r\n"},
			want: []linez.Line{
				{Line: "hello", Incomplete: false},
			},
		})
	})

	t.Run("Multiple lines in single write", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"line1\nline2\nline3\n"},
			want: []linez.Line{
				{Line: "line1", Incomplete: false},
				{Line: "line2", Incomplete: false},
				{Line: "line3", Incomplete: false},
			},
		})
	})

	t.Run("Max exact match with newline", func(t *testing.T) {
		check(t, testScenario{
			max:    5,
			writes: []string{"12345\n"},
			want: []linez.Line{
				{Line: "12345", Incomplete: false},
			},
		})
	})

	t.Run("Max exact match with CRLF", func(t *testing.T) {
		check(t, testScenario{
			max:    5,
			writes: []string{"12345\r\n"},
			want: []linez.Line{
				{Line: "12345", Incomplete: false},
			},
		})
	})

	t.Run("Max exceeded without newline", func(t *testing.T) {
		check(t, testScenario{
			max:    5,
			writes: []string{"1234567890123"},
			want: []linez.Line{
				{Line: "12345", Incomplete: true},
				{Line: "67890", Incomplete: true},
			},
		})
	})

	t.Run("Max exceeded with newline at end", func(t *testing.T) {
		check(t, testScenario{
			max:    5,
			writes: []string{"1234567890123\n"},
			want: []linez.Line{
				{Line: "12345", Incomplete: true},
				{Line: "67890", Incomplete: true},
				{Line: "123", Incomplete: false},
			},
		})
	})

	t.Run("Split write across boundaries", func(t *testing.T) {
		check(t, testScenario{
			max:    10,
			writes: []string{"hello", " world\n", "123\n"},
			want: []linez.Line{
				{Line: "hello worl", Incomplete: true},
				{Line: "d", Incomplete: false},
				{Line: "123", Incomplete: false},
			},
		})
	})

	t.Run("Flush partial line", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"partial"},
			flush:  true,
			want: []linez.Line{
				{Line: "partial", Incomplete: true},
			},
		})
	})

	t.Run("Close flushes partial line", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"partial"},
			close:  true,
			want: []linez.Line{
				{Line: "partial", Incomplete: true},
			},
		})
	})

	t.Run("Flush with trailing CR trims CR", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"partial\r"},
			flush:  true,
			want: []linez.Line{
				{Line: "partial", Incomplete: true},
			},
		})
	})

	t.Run("Empty lines emitted properly", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{"\n\r\n\n"},
			want: []linez.Line{
				{Line: "", Incomplete: false},
				{Line: "", Incomplete: false},
				{Line: "", Incomplete: false},
			},
		})
	})

	t.Run("Empty writes ignored", func(t *testing.T) {
		check(t, testScenario{
			writes: []string{""},
			want:   nil,
		})
	})

	t.Run("Unlimited max uses math.MaxInt", func(t *testing.T) {
		longStr := string(make([]byte, 100000))
		check(t, testScenario{
			max:    -1,
			writes: []string{longStr, "\n"},
			want: []linez.Line{
				{Line: longStr, Incomplete: false},
			},
		})
	})

	t.Run("OnLine callback returns error", func(t *testing.T) {
		check(t, testScenario{
			writes:   []string{"hello\n"},
			lineErr:  errors.New("callback error"),
			writeErr: "failed to drain line buffer: failed to send complete line: onLine callback failed: callback error",
		})
	})

	t.Run("Nil OnLine callback returns error", func(t *testing.T) {
		check(t, testScenario{
			nilCb:    true,
			writes:   []string{"hello\n"},
			writeErr: "failed to drain line buffer: failed to send complete line: onLine callback is nil",
		})
	})

	t.Run("Flush error propagation", func(t *testing.T) {
		check(t, testScenario{
			writes:   []string{"partial"},
			lineErr:  errors.New("callback error"),
			flush:    true,
			flushErr: "failed to flush line buffer: failed to send flushed line: onLine callback failed: callback error",
		})
	})

	t.Run("OnClose invoked successfully on Close", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"partial"},
			close:        true,
			withClose:    true,
			wantCloseCnt: 1,
			want: []linez.Line{
				{Line: "partial", Incomplete: true},
			},
		})
	})

	t.Run("OnClose returns error on Close", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"done\n"},
			close:        true,
			withClose:    true,
			closeErr:     errors.New("close failure"),
			flushErr:     "onClose callback failed: close failure",
			wantCloseCnt: 1,
			want: []linez.Line{
				{Line: "done", Incomplete: false},
			},
		})
	})

	t.Run("OnClose not called if flush fails during Close", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"pending"},
			close:        true,
			withClose:    true,
			lineErr:      errors.New("flush line failure"),
			flushErr:     "failed to flush line buffer during close: failed to send flushed line: onLine callback failed: flush line failure",
			wantCloseCnt: 0,
		})
	})

	t.Run("Close is idempotent and OnClose is only called once", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"data\n"},
			close:        true,
			doubleClose:  true,
			withClose:    true,
			wantCloseCnt: 1,
			want: []linez.Line{
				{Line: "data", Incomplete: false},
			},
		})
	})

	t.Run("Write on closed LineWriter fails", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"data\n"},
			close:        true,
			writeAfter:   "more",
			postCloseErr: "write on closed LineWriter",
			want: []linez.Line{
				{Line: "data", Incomplete: false},
			},
		})
	})

	t.Run("Flush on closed LineWriter fails", func(t *testing.T) {
		check(t, testScenario{
			writes:       []string{"data\n"},
			close:        true,
			flushAfter:   true,
			postCloseErr: "flush on closed LineWriter",
			want: []linez.Line{
				{Line: "data", Incomplete: false},
			},
		})
	})
}
