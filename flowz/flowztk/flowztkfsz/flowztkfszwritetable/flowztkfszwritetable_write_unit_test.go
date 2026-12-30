package flowztkfszwritetable_test

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/hivepartz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowzio"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziochunk"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszwritetable"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type testUser struct {
	ID         int    `json:"id" csv:"id"`
	Name       string `json:"name" csv:"name"`
	Department string `json:"department" csv:"department"`
	Year       int    `json:"year" csv:"year"`
	Month      int    `json:"month" csv:"month"`
}

func readLocalFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func readGzipLocalFile(t *testing.T, path string) string {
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

func TestUnitFszWriteTableUnpartitioned(t *testing.T) {
	type testScenario struct {
		name        string
		extension   string
		items       []testUser
		readGz      bool
		wantContent []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("writetable-unpart")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		destUrl := urlz.MustParse("file://" + tmpDir)
		in := sliceflowz.NewPipe(s.items, len(s.items))

		writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
			Extension: s.extension,
		})

		files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Len(t, files, 1)

		tf := files[0]
		require.NotNil(t, tf.Stat)
		require.NotNil(t, tf.Parts)
		require.Equal(t, 0, tf.Parts.PartsLen())
		require.NotNil(t, tf.Suffix)

		filePath := tf.Stat.Url.Path.String()
		var content string
		if s.readGz {
			content = readGzipLocalFile(t, filePath)
		} else {
			content = readLocalFile(t, filePath)
		}

		for _, want := range s.wantContent {
			require.Contains(t, content, want)
		}
	}

	t.Run("ndjson plain format without partition", func(t *testing.T) {
		check(t, testScenario{
			name:      "ndjson plain",
			extension: ".ndjson",
			items: []testUser{
				{ID: 1, Name: "Alice", Department: "Engineering"},
				{ID: 2, Name: "Bob", Department: "Sales"},
			},
			readGz: false,
			wantContent: []string{
				`"name":"Alice"`,
				`"name":"Bob"`,
			},
		})
	})

	t.Run("csv gzip compressed format without partition", func(t *testing.T) {
		check(t, testScenario{
			name:      "csv gzip",
			extension: ".csv.gz",
			items: []testUser{
				{ID: 1, Name: "Charlie", Department: "Marketing"},
				{ID: 2, Name: "Dave", Department: "Legal"},
			},
			readGz: true,
			wantContent: []string{
				"1,Charlie,Marketing",
				"2,Dave,Legal",
			},
		})
	})
}

func TestUnitFszWriteTablePartitioned(t *testing.T) {
	type testScenario struct {
		name         string
		items        []testUser
		partFunc     func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error)
		expectedDirs []string
		expectedKeys map[string]map[string]string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("writetable-part")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		destUrl := urlz.MustParse("file://" + tmpDir)
		in := sliceflowz.NewPipe(s.items, len(s.items))

		writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
			Extension: ".ndjson",
			Partition: s.partFunc,
		})

		files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		require.NoError(t, err)
		require.Len(t, files, len(s.expectedDirs))

		for _, tf := range files {
			require.NotNil(t, tf.Stat)
			require.NotNil(t, tf.Parts)
			require.NotNil(t, tf.Suffix)

			partStr := tf.Parts.FormatString()
			expectedKeyVals, ok := s.expectedKeys[partStr]
			require.True(t, ok, "unexpected partition: %s", partStr)

			for k, v := range expectedKeyVals {
				require.Equal(t, v, tf.Parts.Get(k))
			}

			// Verify file exists on disk
			filePath := tf.Stat.Url.Path.String()
			_, statErr := os.Stat(filePath)
			require.NoError(t, statErr)
		}
	}

	t.Run("single partition key department", func(t *testing.T) {
		check(t, testScenario{
			name: "dept partition",
			items: []testUser{
				{ID: 1, Name: "Alice", Department: "eng"},
				{ID: 2, Name: "Bob", Department: "eng"},
			},
			partFunc: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
				return hivepartz.From("department", item.Department), nil
			},
			expectedDirs: []string{"department=eng"},
			expectedKeys: map[string]map[string]string{
				"department=eng": {"department": "eng"},
			},
		})
	})

	t.Run("multi-key partition year and month", func(t *testing.T) {
		check(t, testScenario{
			name: "year and month partition",
			items: []testUser{
				{ID: 1, Name: "Alice", Year: 2026, Month: 12},
				{ID: 2, Name: "Bob", Year: 2026, Month: 12},
			},
			partFunc: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
				return hivepartz.From("year", fmt.Sprintf("%d", item.Year), "month", fmt.Sprintf("%02d", item.Month)), nil
			},
			expectedDirs: []string{"year=2026/month=12"},
			expectedKeys: map[string]map[string]string{
				"year=2026/month=12": {"year": "2026", "month": "12"},
			},
		})
	})
}

func TestUnitFszWriteTableMultiPartitionSingleSplit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-mixed")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)

	items := []testUser{
		{ID: 1, Name: "Alice", Department: "eng"},
		{ID: 2, Name: "Bob", Department: "sales"},
		{ID: 3, Name: "Charlie", Department: "eng"},
		{ID: 4, Name: "Dave", Department: "marketing"},
		{ID: 5, Name: "Eve", Department: "sales"},
	}

	in := sliceflowz.NewPipe(items, len(items))

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
		Extension: ".ndjson",
		Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
			return hivepartz.From("department", item.Department), nil
		},
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, files, 3)

	partCounts := make(map[string]int)
	for _, tf := range files {
		dept := tf.Parts.Get("department")
		filePath := tf.Stat.Url.Path.String()
		content := readLocalFile(t, filePath)
		lines := strings.Split(strings.TrimSpace(content), "\n")
		partCounts[dept] = len(lines)

		// Assert each file only contains records for its department
		for _, line := range lines {
			require.Contains(t, line, fmt.Sprintf(`"department":%q`, dept))
		}
	}

	require.Equal(t, 2, partCounts["eng"])
	require.Equal(t, 2, partCounts["sales"])
	require.Equal(t, 1, partCounts["marketing"])
}

func TestUnitFszWriteTableMultiSplit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-multisplit")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)

	items := []testUser{
		{ID: 1, Name: "User1", Department: "eng"},
		{ID: 2, Name: "User2", Department: "eng"},
		{ID: 3, Name: "User3", Department: "eng"},
		{ID: 4, Name: "User4", Department: "eng"},
	}

	// 4 splits of 1 item each
	in := sliceflowz.NewPipe(items, 1)

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
		Extension: ".ndjson",
		Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
			return hivepartz.From("department", item.Department), nil
		},
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 4})
	require.NoError(t, err)
	require.Len(t, files, 4)

	// All files should be in department=eng with part-00000, part-00001, etc.
	seenSuffixes := make(map[string]bool)
	for _, tf := range files {
		require.Equal(t, "eng", tf.Parts.Get("department"))
		suffix := tf.Suffix.String()
		require.False(t, seenSuffixes[suffix], "duplicate suffix: %s", suffix)
		seenSuffixes[suffix] = true
		require.Contains(t, suffix, "department=eng/part-")
	}
}

func TestUnitFszWriteTableCustomNamer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-namer")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)

	items := []testUser{
		{ID: 1, Name: "Alice", Department: "finance"},
	}
	in := sliceflowz.NewPipe(items, 1)

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
		Extension: ".csv",
		Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
			return hivepartz.From("department", item.Department), nil
		},
		Namer: func(splitIndex int, parts *hivepartz.HiveParts) string {
			return fmt.Sprintf("custom_%s_%03d.csv", parts.Get("department"), splitIndex)
		},
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, files, 1)

	require.Equal(t, "department=finance/custom_finance_000.csv", files[0].Suffix.String())
}

func TestUnitFszWriteTableCustomSerializer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-serializer")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)

	items := []testUser{
		{ID: 42, Name: "CustomUser", Department: "ops"},
	}
	in := sliceflowz.NewPipe(items, 1)

	customEncoder := func(ctx context.Context, source flowziospec.Source[testUser], w io.Writer) error {
		buf := make([]testUser, 10)
		for {
			n, err := source(ctx, buf)
			for i := 0; i < n; i++ {
				_, _ = fmt.Fprintf(w, "CUSTOM:%d:%s\n", buf[i].ID, buf[i].Name)
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return err
			}
		}
		return nil
	}

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
		Extension:  ".txt",
		Serializer: flowzio.NewSerial[testUser](customEncoder),
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, files, 1)

	content := readLocalFile(t, files[0].Stat.Url.Path.String())
	require.Equal(t, "CUSTOM:42:CustomUser\n", content)
}

func TestUnitFszWriteTableRawChunks(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-chunks")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)

	chunks := []flowziochunk.Chunk{
		{Data: []byte("chunk-line-1\n")},
		{Data: []byte("chunk-line-2\n")},
	}
	in := sliceflowz.NewPipe(chunks, 2)

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[flowziochunk.Chunk]{
		Extension: ".txt.gz",
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Len(t, files, 1)

	content := readGzipLocalFile(t, files[0].Stat.Url.Path.String())
	require.Equal(t, "chunk-line-1\nchunk-line-2\n", content)
}

func TestUnitFszWriteTableErrorHandling(t *testing.T) {
	type testScenario struct {
		name        string
		suppress    bool
		expectError bool
		errMsg      string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("writetable-err")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		destUrl := urlz.MustParse("file://" + tmpDir)

		items := []testUser{
			{ID: 1, Name: "GoodUser", Department: "eng"},
			{ID: 2, Name: "BadUser", Department: "fail"},
		}
		in := sliceflowz.NewPipe(items, 2)

		writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
			Extension: ".ndjson",
			Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
				if item.Department == "fail" {
					return nil, fmt.Errorf("injected partition error")
				}
				return hivepartz.From("department", item.Department), nil
			},
			OnError: func(u *urlz.Url, err error) error {
				if s.suppress {
					return nil
				}
				return err
			},
		})

		files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		if s.expectError {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.errMsg)
			return
		}

		require.NoError(t, err)
		// Only GoodUser was uploaded
		require.Len(t, files, 1)
		require.Equal(t, "eng", files[0].Parts.Get("department"))
	}

	t.Run("halt on partition error", func(t *testing.T) {
		check(t, testScenario{
			name:        "fail fast",
			suppress:    false,
			expectError: true,
			errMsg:      "injected partition error",
		})
	})

	t.Run("suppress partition error and continue", func(t *testing.T) {
		check(t, testScenario{
			name:        "suppress",
			suppress:    true,
			expectError: false,
		})
	})
}

func TestUnitFszWriteTableDuplicateUrl(t *testing.T) {
	type testScenario struct {
		name        string
		suppress    bool
		expectError bool
		errMsg      string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		tmpDir := filez.CreateTempDir("writetable-dup")
		defer func() { _ = os.RemoveAll(tmpDir) }()

		destUrl := urlz.MustParse("file://" + tmpDir)

		items := []testUser{
			{ID: 1, Name: "User1", Department: "eng"},
			{ID: 2, Name: "User2", Department: "eng"},
		}
		// 2 splits
		in := sliceflowz.NewPipe(items, 1)

		writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
			Extension: ".ndjson",
			Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
				return hivepartz.From("department", item.Department), nil
			},
			Namer: func(splitIndex int, parts *hivepartz.HiveParts) string {
				// Static filename causes collision across split 0 and split 1
				return "static_collision.ndjson"
			},
			OnError: func(u *urlz.Url, err error) error {
				if s.suppress {
					return nil
				}
				return err
			},
		})

		files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
		if s.expectError {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.errMsg)
			return
		}

		require.NoError(t, err)
		// First split succeeds, second split duplicate was suppressed
		require.Len(t, files, 1)
	}

	t.Run("static namer causes duplicate url fail fast", func(t *testing.T) {
		check(t, testScenario{
			name:        "duplicate fail fast",
			suppress:    false,
			expectError: true,
			errMsg:      "duplicate destination url",
		})
	})

	t.Run("suppressed duplicate url cleanly skips duplicate split", func(t *testing.T) {
		check(t, testScenario{
			name:        "suppress duplicate",
			suppress:    true,
			expectError: false,
		})
	})
}

func TestUnitFszWriteTableEmptyPipe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-empty")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	destUrl := urlz.MustParse("file://" + tmpDir)
	var items []testUser
	in := sliceflowz.NewPipe(items, 1)

	writePipe := flowztkfszwritetable.New(in, destUrl, flowztkfszwritetable.Options[testUser]{
		Extension: ".ndjson",
	})

	files, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 1})
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestUnitFszWriteTableRoundTripWithReadTable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tmpDir := filez.CreateTempDir("writetable-roundtrip")
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tableUrl := urlz.MustParse("file://" + tmpDir)

	originalUsers := []testUser{
		{ID: 1, Name: "Alice", Department: "eng"},
		{ID: 2, Name: "Bob", Department: "sales"},
		{ID: 3, Name: "Charlie", Department: "eng"},
		{ID: 4, Name: "Dave", Department: "marketing"},
		{ID: 5, Name: "Eve", Department: "sales"},
		{ID: 6, Name: "Frank", Department: "eng"},
	}

	// 1. Write partitioned table files using flowztkfszwritetable
	inPipe := sliceflowz.NewPipe(originalUsers, 2)
	writePipe := flowztkfszwritetable.New(inPipe, tableUrl, flowztkfszwritetable.Options[testUser]{
		Extension: ".csv.gz",
		Partition: func(ctx context.Context, item testUser) (*hivepartz.HiveParts, error) {
			return hivepartz.From("department", item.Department), nil
		},
	})

	outFiles, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{MaxRoutines: 2})
	require.NoError(t, err)
	require.NotEmpty(t, outFiles)

	// 2. Read back table files using flowztkfszreadtable
	readPipe := flowztkfszreadtable.Read[testUser](tableUrl, flowztkfszreadtable.Options[testUser]{
		BatchSize: 10,
	})

	readElements, err := flowztkcollect.Collect(ctx, readPipe, scheduler.Options{MaxRoutines: 2})
	require.NoError(t, err)
	require.Len(t, readElements, len(originalUsers))

	// 3. Verify all records and partitions match
	readMap := make(map[int]testUser)
	partMap := make(map[int]string)
	for _, el := range readElements {
		readMap[el.Element.ID] = el.Element
		require.NotNil(t, el.File)
		require.NotNil(t, el.File.Parts)
		partMap[el.Element.ID] = el.File.Parts.Get("department")
	}

	for _, orig := range originalUsers {
		got, found := readMap[orig.ID]
		require.True(t, found, "user id %d not found in read output", orig.ID)
		require.Equal(t, orig.Name, got.Name)
		require.Equal(t, orig.Department, got.Department)
		require.Equal(t, orig.Department, partMap[orig.ID])
	}
}
