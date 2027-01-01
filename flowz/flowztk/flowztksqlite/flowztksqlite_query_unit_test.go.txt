package flowztksqlite_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"

	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksqlite"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

func TestUnitQuery(t *testing.T) {
	type testScenario struct {
		name          string
		query         string
		expectedCount int
		checkFirst    func(t *testing.T, first map[string]any)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.ExecContext(ctx, `
		CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, age INTEGER);
		INSERT INTO users (id, name, age) VALUES (1, 'Alice', 30), (2, 'Bob', 25), (3, 'Charlie', 35);
	`)
	require.NoError(t, err)

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		p := flowztksqlite.Query(db, s.query)

		items, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
		require.NoError(t, err)
		require.Len(t, items, s.expectedCount)

		if s.checkFirst != nil && len(items) > 0 {
			s.checkFirst(t, items[0])
		}
	}

	t.Run("Query all rows ordered by id", func(t *testing.T) {
		check(t, testScenario{
			name:          "select all",
			query:         "SELECT id, name, age FROM users ORDER BY id",
			expectedCount: 3,
			checkFirst: func(t *testing.T, first map[string]any) {
				require.Equal(t, int64(1), first["id"])
				require.Equal(t, "Alice", first["name"])
				require.Equal(t, int64(30), first["age"])
			},
		})
	})

	t.Run("Query with WHERE clause filtering", func(t *testing.T) {
		check(t, testScenario{
			name:          "select age > 28",
			query:         "SELECT * FROM users WHERE age > 28 ORDER BY age",
			expectedCount: 2,
			checkFirst: func(t *testing.T, first map[string]any) {
				require.Equal(t, "Alice", first["name"])
			},
		})
	})

	t.Run("Query with 0 matching rows", func(t *testing.T) {
		check(t, testScenario{
			name:          "select non-existent",
			query:         "SELECT * FROM users WHERE age > 100",
			expectedCount: 0,
		})
	})
}

func TestUnitTable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()

	_, err = db.ExecContext(ctx, `
		CREATE TABLE items (id INTEGER PRIMARY KEY, title TEXT);
		INSERT INTO items (id, title) VALUES (10, 'Pen'), (20, 'Notebook');
	`)
	require.NoError(t, err)

	p := flowztksqlite.Table(db, "items")
	items, err := flowztkcollect.Collect(ctx, p, scheduler.Options{})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, int64(10), items[0]["id"])
	require.Equal(t, "Pen", items[0]["title"])
}
