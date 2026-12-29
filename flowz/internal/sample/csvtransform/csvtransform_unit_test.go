package csvtransform_test

import (
	"compress/gzip"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/internal/sample/csvtransform"
	"github.com/stretchr/testify/require"
)

func readGzipFile(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()

	gz, err := gzip.NewReader(f)
	require.NoError(t, err)
	defer gz.Close()

	data, err := io.ReadAll(gz)
	require.NoError(t, err)
	return string(data)
}

func TestUnitCsvTransformPipeline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("flowz-csvtransform-test")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inputDir := tmpDir + "/input"
	outputDir := tmpDir + "/output"

	t.Run("GenerateSampleData creates input csv files", func(t *testing.T) {
		stats, err := csvtransform.GenerateSampleData(ctx, inputDir)
		require.NoError(t, err)
		require.Len(t, stats, 2)

		f0, err := os.ReadFile(stats[0].Url.Path.String())
		require.NoError(t, err)
		require.Contains(t, string(f0), "Alice")
	})

	t.Run("Transform processes and writes compressed csv", func(t *testing.T) {
		inputUrl := urlz.MustParse("file://" + inputDir)
		outputUrl := urlz.MustParse("file://" + outputDir)

		stats, err := csvtransform.Transform(ctx, inputUrl, outputUrl)
		require.NoError(t, err)
		require.NotEmpty(t, stats)

		var sb strings.Builder
		for _, stat := range stats {
			sb.WriteString(readGzipFile(t, stat.Url.Path.String()))
		}
		out := sb.String()

		require.Contains(t, out, "1,ALICE,ENGINEERING,100000,10000")
		require.Contains(t, out, "2,BOB,ENGINEERING,90000,9000")
		require.Contains(t, out, "3,CHARLIE,MARKETING,80000,8000")
		require.Contains(t, out, "4,DAVE,MARKETING,85000,8500")
	})

	t.Run("Run executes full pipeline end to end", func(t *testing.T) {
		in2 := tmpDir + "/in2"
		out2 := tmpDir + "/out2"

		stats, err := csvtransform.Run(ctx, in2, out2)
		require.NoError(t, err)
		require.NotEmpty(t, stats)

		content := readGzipFile(t, stats[0].Url.Path.String())
		require.Contains(t, content, "ALICE")
	})
}
