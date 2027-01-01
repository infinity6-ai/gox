package flowztksqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztksqlite"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/stretchr/testify/require"
)

type Person struct {
	Id   int64
	Name string
}

func (p *Person) RefValues() []any {
	return []any{&p.Id, &p.Name}
}

type Square struct {
	Id   int64
	Size float64
}

func (p *Square) RefValues() []any {
	return []any{&p.Id, &p.Size}
}

func readTable[T flowztksqlite.Row](ctx context.Context, t *testing.T, db *sql.DB, table string) []T {
	t.Helper()
	rs, err := db.QueryContext(ctx, fmt.Sprintf("SELECT * FROM %s ORDER BY id", table))
	require.NoError(t, err)
	defer rs.Close()

	ret := []T{}
	var zero T
	elemType := reflect.TypeOf(zero).Elem()
	for rs.Next() {
		v := reflect.New(elemType).Interface().(T)
		require.NoError(t, rs.Scan(v.RefValues()...))
		ret = append(ret, v)
	}
	require.NoError(t, rs.Err())
	return ret
}

func TestUnitCreate(t *testing.T) {
	type testScenario struct {
		name            string
		persons         []*Person
		squares         []*Square
		commitBatchSize int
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

		afterCalled := false
		opts := flowztksqlite.CreateOptions{
			CommitBatchSize: s.commitBatchSize,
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
			After: func(ctx context.Context, db *sql.DB) error {
				afterCalled = true
				_, err := db.ExecContext(ctx, "CREATE INDEX idx_persons_name ON persons (name);")
				return err
			},
		}

		dbPath, err := flowztksqlite.Create(ctx, tables, opts, scheduler.Options{})
		require.NoError(t, err)
		defer os.Remove(dbPath)

		require.True(t, afterCalled)

		// Verify database contents
		db, err := sql.Open("sqlite3", dbPath)
		require.NoError(t, err)
		defer db.Close()

		gotPersons := readTable[*Person](ctx, t, db, "persons")
		require.Equal(t, s.persons, gotPersons)

		gotSquares := readTable[*Square](ctx, t, db, "squares")
		require.Equal(t, s.squares, gotSquares)
	}

	t.Run("Multiple tables with multiple rows", func(t *testing.T) {
		check(t, testScenario{
			name: "5 persons and 5 squares with batch size 2",
			persons: []*Person{
				{Id: 1, Name: "Alice"},
				{Id: 2, Name: "Bob"},
				{Id: 3, Name: "Charlie"},
				{Id: 4, Name: "Dave"},
				{Id: 5, Name: "Eve"},
			},
			squares: []*Square{
				{Id: 1, Size: 1.0},
				{Id: 2, Size: 2.0},
				{Id: 3, Size: 3.1},
				{Id: 4, Size: 4.2},
				{Id: 5, Size: 5.5},
			},
			commitBatchSize: 2, // Forces transaction rotation
		})
	})

	t.Run("Empty tables", func(t *testing.T) {
		check(t, testScenario{
			name:            "empty persons and squares",
			persons:         []*Person{},
			squares:         []*Square{},
			commitBatchSize: 100,
		})
	})
}
