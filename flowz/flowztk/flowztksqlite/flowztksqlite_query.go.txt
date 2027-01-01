package flowztksqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"sync"

	"github.com/infinity6-ai/gox/flowz/adapter/genflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

type queryState struct {
	mu      sync.Mutex
	rows    *sql.Rows
	columns []string
	closed  bool
}

// Query creates a pull generator Pipe streaming query results as row maps.
// It executes on the caller's call stack without spawning uncoordinated goroutines.
func Query(db *sql.DB, query string, args ...any) flowz.Pipe[map[string]any] {
	return genflowz.New(genflowz.Options[map[string]any, any, *queryState]{
		Name: fmt.Sprintf("sqlite_query(%s)", query),
		BeginPipe: func(ctx context.Context) (genflowz.PipeConfig[*queryState], error) {
			rows, err := db.QueryContext(ctx, query, args...)
			if err != nil {
				return genflowz.PipeConfig[*queryState]{}, fmt.Errorf("sqlite query: %w", err)
			}

			columns, err := rows.Columns()
			if err != nil {
				_ = rows.Close()
				return genflowz.PipeConfig[*queryState]{}, fmt.Errorf("sqlite query columns: %w", err)
			}

			return genflowz.PipeConfig[*queryState]{
				State: &queryState{
					rows:    rows,
					columns: columns,
				},
			}, nil
		},
		EmitElements: func(ctx context.Context, state genflowz.SplitState[any, *queryState], out []map[string]any) (int, error) {
			qs := state.Pipe.State
			if qs == nil {
				return 0, io.EOF
			}

			qs.mu.Lock()
			defer qs.mu.Unlock()

			if qs.closed {
				return 0, io.EOF
			}

			cols := qs.columns
			numCols := len(cols)
			n := 0

			for n < len(out) {
				if err := ctx.Err(); err != nil {
					return n, fmt.Errorf("sqlite query emit context: %w", err)
				}

				if !qs.rows.Next() {
					qs.closed = true
					err := qs.rows.Err()
					_ = qs.rows.Close()
					if err != nil {
						return n, fmt.Errorf("sqlite query next: %w", err)
					}
					if n > 0 {
						return n, io.EOF
					}
					return 0, io.EOF
				}

				values := make([]any, numCols)
				scanArgs := make([]any, numCols)
				for i := range values {
					scanArgs[i] = &values[i]
				}

				if err := qs.rows.Scan(scanArgs...); err != nil {
					qs.closed = true
					_ = qs.rows.Close()
					return n, fmt.Errorf("sqlite query scan: %w", err)
				}

				rowMap := make(map[string]any, numCols)
				for i, colName := range cols {
					val := values[i]
					if b, ok := val.([]byte); ok {
						rowMap[colName] = string(b)
					} else {
						rowMap[colName] = val
					}
				}
				out[n] = rowMap
				n++
			}

			return n, nil
		},
		ClosePipe: func(ctx context.Context, state genflowz.PipeState[*queryState]) {
			qs := state.State
			if qs != nil {
				qs.mu.Lock()
				defer qs.mu.Unlock()
				if !qs.closed {
					qs.closed = true
					_ = qs.rows.Close()
				}
			}
		},
	})
}

// Table streams all rows from the specified table name.
func Table(db *sql.DB, table string) flowz.Pipe[map[string]any] {
	return Query(db, fmt.Sprintf("SELECT * FROM %q", table))
}
