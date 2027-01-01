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
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksqlite"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fszjson"
	"github.com/stretchr/testify/require"
)

type Product struct {
	Id    int64
	Title string
	Price float64
}

func (p *Product) RefValues() []any {
	return []any{&p.Id, &p.Title, &p.Price}
}

func TestUnitAllSqliteTasks(t *testing.T) {
	type testScenario struct {
		name     string
		persons  []*Person
		products []*Product
		minPrice float64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		// ---------------------------------------------------------------
		// Phase 1: Create SQLite DB using flowztksqlite.ToRowValues & Create
		// ---------------------------------------------------------------
		personPipe := flowztksqlite.ToRowValues(sliceflowz.NewPipe(s.persons, 2))
		productPipe := flowztksqlite.ToRowValues(sliceflowz.NewPipe(s.products, 2))

		tables := map[string]flowz.Pipe[[]any]{
			"persons":  personPipe,
			"products": productPipe,
		}

		createOpts := flowztksqlite.CreateOptions{
			CommitBatchSize: 2,
			Before: func(ctx context.Context, db *sql.DB) error {
				if _, err := db.ExecContext(ctx, "CREATE TABLE persons (id INTEGER PRIMARY KEY, name TEXT);"); err != nil {
					return err
				}
				if _, err := db.ExecContext(ctx, "CREATE TABLE products (id INTEGER PRIMARY KEY, title TEXT, price REAL);"); err != nil {
					return err
				}
				return nil
			},
			Insert: func(ctx context.Context, table string) string {
				if table == "persons" {
					return "INSERT INTO persons VALUES (?, ?)"
				}
				return "INSERT INTO products VALUES (?, ?, ?)"
			},
			After: func(ctx context.Context, db *sql.DB) error {
				_, err := db.ExecContext(ctx, "CREATE INDEX idx_products_price ON products (price);")
				return err
			},
		}

		dbPath, err := flowztksqlite.Create(ctx, tables, createOpts, scheduler.Options{})
		require.NoError(t, err)
		defer os.Remove(dbPath)

		// ---------------------------------------------------------------
		// Phase 2: Query SQLite DB using flowztksqlite.Table & Query
		// ---------------------------------------------------------------
		db, err := sql.Open("sqlite3", dbPath)
		require.NoError(t, err)
		defer db.Close()

		// Test Table streaming
		tablePipe := flowztksqlite.Table(db, "persons")
		queriedPersons, err := flowztkcollect.Collect(ctx, tablePipe, scheduler.Options{})
		require.NoError(t, err)
		require.Len(t, queriedPersons, len(s.persons))
		for i, p := range s.persons {
			require.Equal(t, p.Id, queriedPersons[i]["id"])
			require.Equal(t, p.Name, queriedPersons[i]["name"])
		}

		// Test Query streaming with WHERE filter, projected with flowztkmap.Map
		queryPipe := flowztksqlite.Query(db, "SELECT id, title, price FROM products WHERE price > ? ORDER BY price DESC", s.minPrice)
		titlePipe := flowztkmap.Map(queryPipe, func(row map[string]any) string {
			return fmt.Sprintf("%v: $%.2f", row["title"], row["price"])
		})
		titles, err := flowztkcollect.Collect(ctx, titlePipe, scheduler.Options{})
		require.NoError(t, err)

		var expectedTitles []string
		for _, prod := range s.products {
			if prod.Price > s.minPrice {
				expectedTitles = append(expectedTitles, fmt.Sprintf("%v: $%.2f", prod.Title, prod.Price))
			}
		}
		require.Len(t, titles, len(expectedTitles))

		// ---------------------------------------------------------------
		// Phase 3: Dump all tables to fsz using flowztksqlite.Dump
		// ---------------------------------------------------------------
		tmpDumpDir := pathz.MustParse(filez.CreateTempDir("sqlite-all-tasks-dump"))
		defer os.RemoveAll(tmpDumpDir.String())
		destUrl := urlz.MustParse("file://" + tmpDumpDir.String())

		gzipOpt := true
		dumpOpts := flowztksqlite.DumpOptions{
			DbPath:  dbPath,
			DestDir: destUrl,
			Gzip:    &gzipOpt,
		}

		err = flowztksqlite.Dump(ctx, dumpOpts)
		require.NoError(t, err)

		// ---------------------------------------------------------------
		// Phase 4: Read back and verify dumped fsz JSON files
		// ---------------------------------------------------------------
		var downloadedPersons []map[string]any
		foundPersons, _, err := fszjson.DownloadSlice(ctx, &downloadedPersons, fszjson.DownloadOptions{
			Url:  destUrl.MustJoinPathString("persons", "data.json.gz"),
			Gzip: true,
		})
		require.NoError(t, err)
		require.True(t, foundPersons)
		require.Len(t, downloadedPersons, len(s.persons))

		var downloadedProducts []map[string]any
		foundProducts, _, err := fszjson.DownloadSlice(ctx, &downloadedProducts, fszjson.DownloadOptions{
			Url:  destUrl.MustJoinPathString("products", "data.json.gz"),
			Gzip: true,
		})
		require.NoError(t, err)
		require.True(t, foundProducts)
		require.Len(t, downloadedProducts, len(s.products))

		for i, prod := range s.products {
			require.Equal(t, fmt.Sprint(prod.Id), fmt.Sprint(downloadedProducts[i]["id"]))
			require.Equal(t, prod.Title, downloadedProducts[i]["title"])
			require.Equal(t, fmt.Sprint(prod.Price), fmt.Sprint(downloadedProducts[i]["price"]))
		}
	}

	t.Run("End-to-End Pipeline: Create -> Table -> Query -> Dump -> Verify", func(t *testing.T) {
		check(t, testScenario{
			name: "full lifecycle with 3 persons and 3 products",
			persons: []*Person{
				{Id: 1, Name: "Alice"},
				{Id: 2, Name: "Bob"},
				{Id: 3, Name: "Charlie"},
			},
			products: []*Product{
				{Id: 101, Title: "Laptop", Price: 1299.99},
				{Id: 102, Title: "Mouse", Price: 29.99},
				{Id: 103, Title: "Keyboard", Price: 89.50},
			},
			minPrice: 50.0,
		})
	})
}
