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
		max      int
		writes   []string
		flush    bool
		close    bool
		want     []linez.Line
		lineErr  error
		writeErr string
		flushErr string
		nilCb    bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var got []linez.Line
		w := &linewriterz.LineWriter{
			Max: s.max,
		}

		if !s.nilCb {
			w.Line = func(line *linez.Line) error {
				got = append(got, *line)
				return s.lineErr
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
		// Use -1 to trigger math.MaxInt
		longStr := string(make([]byte, 100000))
		check(t, testScenario{
			max:    -1,
			writes: []string{longStr, "\n"},
			want: []linez.Line{
				{Line: longStr, Incomplete: false},
			},
		})
	})

	t.Run("Line callback returns error", func(t *testing.T) {
		check(t, testScenario{
			writes:   []string{"hello\n"},
			lineErr:  errors.New("callback error"),
			writeErr: "failed to drain line buffer: failed to send complete line: line callback failed: callback error",
		})
	})

	t.Run("Nil line callback returns error", func(t *testing.T) {
		check(t, testScenario{
			nilCb:    true,
			writes:   []string{"hello\n"},
			writeErr: "failed to drain line buffer: failed to send complete line: line callback is nil",
		})
	})

	t.Run("Flush error propagation", func(t *testing.T) {
		check(t, testScenario{
			writes:   []string{"partial"},
			lineErr:  errors.New("callback error"),
			flush:    true,
			flushErr: "failed to flush line buffer: failed to send flushed line: line callback failed: callback error",
		})
	})
}
