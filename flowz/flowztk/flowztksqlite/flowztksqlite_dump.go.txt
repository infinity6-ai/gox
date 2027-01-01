package flowztksqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/commonz/validation/checker"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/fsz/fszjson"
)

// DumpOptions configures the database dump task.
type DumpOptions struct {
	// DbPath is the path to the source SQLite database file.
	DbPath string

	// DestDir is the target base directory URL (e.g. file:///path/to/dir or gs://bucket/dir).
	DestDir *urlz.Url

	// Gzip specifies whether to compress the output JSON lines with Gzip. Defaults to true if nil.
	Gzip *bool
}

func (o *DumpOptions) fix() {
	checker.StrNotEmpty(o.DbPath, "opts.DbPath")
	checker.NotNil(o.DestDir, "opts.DestDir")
}

// GetTables queries the SQLite catalog and returns a sorted list of all non-internal user tables.
func GetTables(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("sqlite get tables query: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("sqlite get tables scan: %w", err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite get tables rows: %w", err)
	}
	return tables, nil
}

// DumpTable streams all rows from the specified table into targetUrl as JSON lines (optionally gzipped).
func DumpTable(ctx context.Context, db *sql.DB, tableName string, targetUrl *urlz.Url, useGzip bool) error {
	tablePipe := Table(db, tableName)

	var currentSplit flowz.Split[map[string]any]
	defer func() {
		if currentSplit != nil {
			_ = currentSplit.Close()
		}
	}()

	rowBuf := make([]map[string]any, 1)

	nextRow := func() (map[string]any, bool, error) {
		for {
			if currentSplit == nil {
				var splitBuf [1]flowz.Split[map[string]any]
				n, err := tablePipe.ReadSplits(ctx, splitBuf[:])
				if err == io.EOF && n == 0 {
					return nil, false, nil
				}
				if err != nil && err != io.EOF {
					return nil, false, fmt.Errorf("sqlite dump read splits: %w", err)
				}
				if n == 0 {
					return nil, false, nil
				}
				currentSplit = splitBuf[0]
			}

			rn, rErr := currentSplit.Read(ctx, rowBuf, 1)
			if rn > 0 {
				return rowBuf[0], true, nil
			}
			if rErr == io.EOF {
				_ = currentSplit.Close()
				currentSplit = nil
				continue
			}
			if rErr != nil {
				return nil, false, fmt.Errorf("sqlite dump read element: %w", rErr)
			}
		}
	}

	if err := fszjson.Upload(ctx, nextRow, fszjson.UploadOptions{
		Url:  targetUrl,
		Gzip: useGzip,
	}); err != nil {
		return fmt.Errorf("sqlite dump upload %s: %w", targetUrl, err)
	}

	return nil
}

// Dump discovers all user tables in dbPath and exports each table into DestDir/<table_name>/data.json[.gz].
func Dump(ctx context.Context, opts DumpOptions) error {
	opts.fix()

	db, err := sql.Open("sqlite3", opts.DbPath)
	if err != nil {
		return fmt.Errorf("sqlite dump open db: %w", err)
	}
	defer db.Close()

	tables, err := GetTables(ctx, db)
	if err != nil {
		return fmt.Errorf("sqlite dump get tables: %w", err)
	}

	useGzip := true
	if opts.Gzip != nil {
		useGzip = *opts.Gzip
	}

	for _, table := range tables {
		filename := "data.json"
		if useGzip {
			filename = "data.json.gz"
		}
		targetUrl := opts.DestDir.MustJoinPathString(table, filename)

		if err := DumpTable(ctx, db, table, targetUrl, useGzip); err != nil {
			return fmt.Errorf("sqlite dump table %s: %w", table, err)
		}
	}
	return nil
}
