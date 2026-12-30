package flowztksqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksqlite"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fszjson"
	"github.com/stretchr/testify/require"
)

func TestUnitDump(t *testing.T) {
	type testScenario struct {
		name    string
		gzip    bool
		persons []*Person
		squares []*Square
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		pPersons := flowztksqlite.ToRowValues(sliceflowz.NewPipe(s.persons, 2))
		pSquares := flowztksqlite.ToRowValues(sliceflowz.NewPipe(s.squares, 2))

		tables := map[string]flowz.Pipe[[]any]{
			"persons": pPersons,
			"squares": pSquares,
		}

		opts := flowztksqlite.CreateOptions{
			Before: func(ctx context.Context, db *sql.DB) error {
				if _, err := db.ExecContext(ctx, "CREATE TABLE persons (id INTEGER PRIMARY KEY, name TEXT);"); err != nil {
					return err
				}
				if _, err := db.ExecContext(ctx, "CREATE TABLE squares (id INTEGER PRIMARY KEY, size REAL);"); err != nil {
					return err
				}
				return nil
			},
			Insert: func(ctx context.Context, table string) string {
				return fmt.Sprintf("INSERT INTO %s VALUES (?, ?)", table)
			},
		}

		dbPath, err := flowztksqlite.Create(ctx, tables, opts, scheduler.Options{})
		require.NoError(t, err)
		defer os.Remove(dbPath)

		// 2. Dump database to destination dir
		tmpDumpDir := pathz.MustParse(filez.CreateTempDir("sqlite-dump"))
		defer os.RemoveAll(tmpDumpDir.String())
		destUrl := urlz.MustParse("file://" + tmpDumpDir.String())

		gzipOpt := s.gzip
		dumpOpts := flowztksqlite.DumpOptions{
			DbPath:  dbPath,
			DestDir: destUrl,
			Gzip:    &gzipOpt,
		}

		err = flowztksqlite.Dump(ctx, dumpOpts)
		require.NoError(t, err)

		// 3. Verify files and read them back
		filename := "data.json"
		if s.gzip {
			filename = "data.json.gz"
		}

		personsUrl := destUrl.MustJoinPathString("persons", filename)
		var downloadedPersons []map[string]any
		found, _, err := fszjson.DownloadSlice(ctx, &downloadedPersons, fszjson.DownloadOptions{
			Url:  personsUrl,
			Gzip: s.gzip,
		})
		require.NoError(t, err)
		require.True(t, found)
		require.Len(t, downloadedPersons, len(s.persons))
		for i, p := range s.persons {
			require.Equal(t, fmt.Sprint(p.Id), fmt.Sprint(downloadedPersons[i]["id"]))
			require.Equal(t, p.Name, downloadedPersons[i]["name"])
		}

		squaresUrl := destUrl.MustJoinPathString("squares", filename)
		var downloadedSquares []map[string]any
		found, _, err = fszjson.DownloadSlice(ctx, &downloadedSquares, fszjson.DownloadOptions{
			Url:  squaresUrl,
			Gzip: s.gzip,
		})
		require.NoError(t, err)
		require.True(t, found)
		require.Len(t, downloadedSquares, len(s.squares))
		for i, sq := range s.squares {
			require.Equal(t, fmt.Sprint(sq.Id), fmt.Sprint(downloadedSquares[i]["id"]))
			require.Equal(t, fmt.Sprint(sq.Size), fmt.Sprint(downloadedSquares[i]["size"]))
		}
	}

	t.Run("Dump with Gzip compression", func(t *testing.T) {
		check(t, testScenario{
			name: "dump gzipped tables",
			gzip: true,
			persons: []*Person{
				{Id: 1, Name: "Alice"},
				{Id: 2, Name: "Bob"},
			},
			squares: []*Square{
				{Id: 1, Size: 1.5},
				{Id: 2, Size: 3.0},
			},
		})
	})

	t.Run("Dump uncompressed JSON", func(t *testing.T) {
		check(t, testScenario{
			name: "dump uncompressed json tables",
			gzip: false,
			persons: []*Person{
				{Id: 10, Name: "John"},
			},
			squares: []*Square{
				{Id: 20, Size: 4.5},
			},
		})
	})
}
