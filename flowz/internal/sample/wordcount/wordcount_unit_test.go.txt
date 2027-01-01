package wordcount_test

import . "github.com/infinity6-ai/gox/flowz/internal/sample/wordcount"

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"testing"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/stretchr/testify/require"
)

func TestUnitWordCountBasic(t *testing.T) {
	type testScenario struct {
		name     string
		lines    []string
		expected []WordCount
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		inPipe := sliceflowz.NewPipe(s.lines, 2)
		results, err := Run(ctx, inPipe, Options{})
		require.NoError(t, err)
		require.Equal(t, s.expected, results)
	}

	t.Run("counts and ranks words across multiple lines", func(t *testing.T) {
		check(t, testScenario{
			name: "counts and ranks words across multiple lines",
			lines: []string{
				"my first file",
				"my second file",
				"a file is a file",
			},
			expected: []WordCount{
				{Word: "file", Count: 4},
				{Word: "a", Count: 2},
				{Word: "my", Count: 2},
				{Word: "first", Count: 1},
				{Word: "is", Count: 1},
				{Word: "second", Count: 1},
			},
		})
	})

	t.Run("counts words with punctuation and numbers", func(t *testing.T) {
		check(t, testScenario{
			name: "counts words with punctuation and numbers",
			lines: []string{
				"Hello, world! 123 hello.",
			},
			expected: []WordCount{
				{Word: "hello", Count: 2},
				{Word: "123", Count: 1},
				{Word: "world", Count: 1},
			},
		})
	})
}

func TestUnitWordCountSerialization(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		results := []WordCount{
			{Word: "alpha", Count: 100},
			{Word: "beta", Count: 50},
			{Word: "gamma", Count: 25},
		}

		serial, err := flowzio.ByExt[WordCount](nil, "wordcounts.json.gz")
		require.NoError(t, err)

		var buf bytes.Buffer
		source := func(ctx context.Context, dst []WordCount) (int, error) {
			if len(results) == 0 {
				return 0, io.EOF
			}
			n := copy(dst, results)
			results = results[n:]
			return n, nil
		}

		err = serial.Serializer.Serial(ctx, source, &buf)
		require.NoError(t, err)

		results = []WordCount{
			{Word: "alpha", Count: 100},
			{Word: "beta", Count: 50},
			{Word: "gamma", Count: 25},
		}
		stream, err := serial.Deserializer.Deserial(bytes.NewReader(buf.Bytes()))
		require.NoError(t, err)
		defer stream.Close()

		var decoded []WordCount
		readBuf := make([]WordCount, 10)
		for {
			n, rErr := stream.Read(ctx, readBuf)
			if n > 0 {
				decoded = append(decoded, readBuf[:n]...)
			}
			if rErr == io.EOF {
				break
			}
			require.NoError(t, rErr)
		}
		require.Equal(t, results, decoded)
	}

	t.Run("serializes word count results to compressed json stream via ByExt", func(t *testing.T) {
		check(t, testScenario{
			name: "serializes word count results to compressed json stream via ByExt",
		})
	})
}

func TestUnitWordCountRunStream(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var streamData bytes.Buffer
		for i := 1; i <= 1000; i++ {
			streamData.WriteString("echo stream token\n")
		}

		results, err := RunStream(ctx, &streamData, Options{})
		require.NoError(t, err)

		require.Equal(t, []WordCount{
			{Word: "echo", Count: 1000},
			{Word: "stream", Count: 1000},
			{Word: "token", Count: 1000},
		}, results)
	}

	t.Run("streams 1000 lines without buffering whole file in memory", func(t *testing.T) {
		check(t, testScenario{
			name: "streams 1000 lines without buffering whole file in memory",
		})
	})
}

type numberStreamReader struct {
	current int
	max     int
	buf     []byte
}

func (r *numberStreamReader) Read(p []byte) (int, error) {
	if len(r.buf) > 0 {
		n := copy(p, r.buf)
		r.buf = r.buf[n:]
		return n, nil
	}
	if r.current > r.max {
		return 0, io.EOF
	}

	for len(r.buf) < len(p) && r.current <= r.max {
		r.buf = append(r.buf, []byte(strconv.Itoa(r.current))...)
		r.buf = append(r.buf, '\n')
		r.current++
	}

	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func TestUnitWordCountLargeStreamDeadlockPrevention(t *testing.T) {
	type testScenario struct {
		name      string
		itemCount int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		reader := &numberStreamReader{
			current: 1,
			max:     s.itemCount,
		}

		results, err := RunStream(ctx, reader, Options{})
		require.NoError(t, err)
		require.Len(t, results, s.itemCount)
		require.Equal(t, 1, results[0].Count) // Every number appears exactly once
	}

	t.Run("processes 10k unique items without deadlock", func(t *testing.T) {
		check(t, testScenario{
			name:      "processes 10k unique items without deadlock",
			itemCount: 10_000,
		})
	})
}

func TestUnitWordCountPrint(t *testing.T) {
	type testScenario struct {
		name     string
		lines    []string
		expected string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		reader := bytes.NewBufferString("")
		for _, line := range s.lines {
			reader.WriteString(line + "\n")
		}

		var outBuf bytes.Buffer
		err := Print(ctx, reader, &outBuf)
		require.NoError(t, err)
		require.Equal(t, s.expected, outBuf.String())
	}

	t.Run("prints ranked word counts to writer", func(t *testing.T) {
		check(t, testScenario{
			name: "prints ranked word counts to writer",
			lines: []string{
				"apple banana apple",
				"banana cherry",
			},
			expected: "apple                2\nbanana               2\ncherry               1\n",
		})
	})

	t.Run("truncates output to top 10 lines when more words exist", func(t *testing.T) {
		check(t, testScenario{
			name: "truncates output to top 10 lines when more words exist",
			lines: []string{
				"w1 w2 w3 w4 w5 w6 w7 w8 w9 w10 w11 w12",
			},
			expected: "w1                   1\nw10                  1\nw11                  1\nw12                  1\nw2                   1\nw3                   1\nw4                   1\nw5                   1\nw6                   1\nw7                   1\n",
		})
	})
}
