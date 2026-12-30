// Package flowztksqlite provides high-performance SQLite database generation and querying tasks for flowz.
package flowztksqlite

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"sync/atomic"

	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"

	"github.com/infinity6-ai/gox/commonz/filez"
	"github.com/infinity6-ai/gox/commonz/validation/checker"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Row represents an entity that can provide its column reference values.
type Row interface {
	RefValues() []any
}

// ToRowValues lazily transforms a Pipe of Row instances into a Pipe of []any column slices.
func ToRowValues[T Row](in flowz.Pipe[T]) flowz.Pipe[[]any] {
	return flowztkmap.Map(in, func(value T) []any {
		return value.RefValues()
	})
}

// CreateOptions configures the bulk SQLite creation task.
type CreateOptions struct {
	// Path is the target database file. If empty, a temporary file is created.
	Path string

	// Before is invoked immediately after the database is opened with high-speed pragmas.
	// Typically used to execute DDL statements (e.g. CREATE TABLE).
	Before func(ctx context.Context, db *sql.DB) error

	// Insert returns the SQL INSERT statement for a given table name.
	Insert func(ctx context.Context, table string) string

	// After is invoked after all rows are inserted, before VACUUM and ANALYZE.
	// Typically used to create secondary indexes and views.
	After func(ctx context.Context, db *sql.DB) error

	// CommitBatchSize specifies how many rows are inserted per transaction. Defaults to 100,000 if <= 0.
	CommitBatchSize int
}

func (c *CreateOptions) fix() {
	if c.Path == "" {
		c.Path = filez.CreateTempFile("sqlite", nil)
		_ = os.Remove(c.Path)
	}
	checker.NotNil(c.Insert, "opts.Insert")
	if c.CommitBatchSize <= 0 {
		c.CommitBatchSize = 100_000
	}
}

// CreateTask is an active task that streams rows from multiple table pipes into an SQLite database.
type CreateTask struct {
	task.Base
	mu              sync.Mutex
	tables          map[string]flowz.Pipe[[]any]
	tableNames      []string
	opts            CreateOptions
	db              *sql.DB
	currentTableIdx int
	currentTx       *sql.Tx
	currentStmt     *sql.Stmt
	rowsInTx        int
	totalRows       atomic.Int64
	completed       bool
}

// NewCreate constructs a CreateTask ready to be registered in a scheduler.
func NewCreate(tables map[string]flowz.Pipe[[]any], opts CreateOptions) (*CreateTask, error) {
	opts.fix()

	names := make([]string, 0, len(tables))
	for name := range tables {
		names = append(names, name)
	}
	slices.Sort(names)

	return &CreateTask{
		tables:     tables,
		tableNames: names,
		opts:       opts,
	}, nil
}

// Path returns the path of the created SQLite database file.
func (t *CreateTask) Path() string {
	return t.opts.Path
}

// RunBegin initializes the database connection and applies initial tuning pragmas.
func (t *CreateTask) RunBegin(ctx context.Context) error {
	_ = os.Remove(t.opts.Path)

	db, err := sql.Open("sqlite3", t.opts.Path)
	if err != nil {
		return fmt.Errorf("sqlite create open: %w", err)
	}
	t.db = db

	pragmas := []string{
		"PRAGMA page_size = 16384;",
		"PRAGMA journal_mode = OFF;",
		"PRAGMA synchronous = OFF;",
		"PRAGMA locking_mode = EXCLUSIVE;",
		"PRAGMA cache_size = -128000;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return fmt.Errorf("sqlite create pragma %s: %w", p, err)
		}
	}

	if t.opts.Before != nil {
		if err := t.opts.Before(ctx, db); err != nil {
			_ = db.Close()
			return fmt.Errorf("sqlite create before hook: %w", err)
		}
	}

	return nil
}

// RoutineDemand advertises demand for a single worker to insert rows.
func (t *CreateTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() >= task.StatusFinalizing {
		return 0
	}
	if t.ActiveRoutines() > 0 {
		return 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.completed {
		return 0
	}
	if t.currentTableIdx >= len(t.tableNames) {
		return 1 // Ready to complete
	}

	tableName := t.tableNames[t.currentTableIdx]
	pipe := t.tables[tableName]
	if pipe == nil {
		return 1
	}

	ready := pipe.IsReadyNewSplits()
	if ready <= 0 {
		if count, known := pipe.GetSplitTotal().Get(); known && count == 0 {
			return 1 // Claim EOF for empty pipe
		}
		return 0
	}
	return 1
}

// RunOne drains available splits for the current table or advances to the next table.
func (t *CreateTask) RunOne(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.completed {
		return io.EOF
	}

	for t.currentTableIdx < len(t.tableNames) {
		tableName := t.tableNames[t.currentTableIdx]
		pipe := t.tables[tableName]

		if t.currentStmt == nil {
			tx, err := t.db.BeginTx(ctx, nil)
			if err != nil {
				return fmt.Errorf("sqlite create begin tx table %s: %w", tableName, err)
			}
			t.currentTx = tx

			insertSQL := t.opts.Insert(ctx, tableName)
			stmt, err := tx.PrepareContext(ctx, insertSQL)
			if err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("sqlite create prepare insert table %s: %w", tableName, err)
			}
			t.currentStmt = stmt
			t.rowsInTx = 0
		}

		var splitBuf [1]flowz.Split[[]any]
		n, err := pipe.ReadSplits(ctx, splitBuf[:])
		if err != nil && err != io.EOF {
			return fmt.Errorf("sqlite create read splits table %s: %w", tableName, err)
		}

		if n > 0 {
			split := splitBuf[0]
			buf := make([][]any, 256)
			for {
				readCount, rErr := split.Read(ctx, buf, len(buf))
				for i := 0; i < readCount; i++ {
					if _, execErr := t.currentStmt.ExecContext(ctx, buf[i]...); execErr != nil {
						_ = split.Close()
						return fmt.Errorf("sqlite create exec row table %s: %w", tableName, execErr)
					}
					t.rowsInTx++
					t.totalRows.Add(1)

					if t.rowsInTx >= t.opts.CommitBatchSize {
						if err := t.commitAndRotateTx(ctx, tableName); err != nil {
							_ = split.Close()
							return err
						}
					}
				}

				if rErr == io.EOF {
					break
				}
				if rErr != nil {
					_ = split.Close()
					return fmt.Errorf("sqlite create read split elements table %s: %w", tableName, rErr)
				}
			}
			_ = split.Close()
		}

		if err == io.EOF {
			// This table is finished. Commit and move to next table.
			if err := t.currentStmt.Close(); err != nil {
				return fmt.Errorf("sqlite create close stmt table %s: %w", tableName, err)
			}
			t.currentStmt = nil

			if err := t.currentTx.Commit(); err != nil {
				return fmt.Errorf("sqlite create commit tx table %s: %w", tableName, err)
			}
			t.currentTx = nil
			t.rowsInTx = 0

			t.currentTableIdx++
			continue
		}

		// n == 0 and err == nil means upstream not ready yet, yield routine
		return nil
	}

	t.completed = true
	return io.EOF
}

func (t *CreateTask) commitAndRotateTx(ctx context.Context, tableName string) error {
	if err := t.currentStmt.Close(); err != nil {
		return fmt.Errorf("sqlite create rotate close stmt: %w", err)
	}
	if err := t.currentTx.Commit(); err != nil {
		return fmt.Errorf("sqlite create rotate commit tx: %w", err)
	}

	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite create rotate begin tx: %w", err)
	}
	t.currentTx = tx

	insertSQL := t.opts.Insert(ctx, tableName)
	stmt, err := tx.PrepareContext(ctx, insertSQL)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("sqlite create rotate prepare insert: %w", err)
	}
	t.currentStmt = stmt
	t.rowsInTx = 0
	return nil
}

// RunFinalize executes completion pragmas, the After hook, VACUUM, and ANALYZE.
func (t *CreateTask) RunFinalize(ctx context.Context) error {
	if t.db == nil {
		return nil
	}
	defer t.db.Close()

	finalPragmas := []string{
		"PRAGMA cache_size = -64000;",
		"PRAGMA temp_store = FILE;",
		"PRAGMA max_page_count = 2147483646;",
		"PRAGMA soft_heap_limit = 134217728;",
	}
	for _, p := range finalPragmas {
		if _, err := t.db.ExecContext(ctx, p); err != nil {
			return fmt.Errorf("sqlite create final pragma %s: %w", p, err)
		}
	}

	if t.opts.After != nil {
		if err := t.opts.After(ctx, t.db); err != nil {
			return fmt.Errorf("sqlite create after hook: %w", err)
		}
	}

	if _, err := t.db.ExecContext(ctx, "VACUUM;"); err != nil {
		return fmt.Errorf("sqlite create vacuum: %w", err)
	}
	if _, err := t.db.ExecContext(ctx, "ANALYZE;"); err != nil {
		return fmt.Errorf("sqlite create analyze: %w", err)
	}

	return nil
}

// StageSnapshot returns telemetry snapshot of inserted rows.
func (t *CreateTask) StageSnapshot() metric.StageSnapshot {
	snap := metric.TelemetrySnapshot{
		ElementsIn: t.totalRows.Load(),
	}
	return metric.NewStageSnapshot("sqlite_create", snap)
}

// Create is a convenience helper that executes a CreateTask under the scheduler and returns the database path.
func Create(ctx context.Context, tables map[string]flowz.Pipe[[]any], opts CreateOptions, schedOpts scheduler.Options) (string, error) {
	creator, err := NewCreate(tables, opts)
	if err != nil {
		return "", fmt.Errorf("sqlite create new: %w", err)
	}

	sched := scheduler.New(schedOpts)
	sched.Register(creator)

	if err := sched.Run(ctx); err != nil {
		return "", fmt.Errorf("sqlite create run: %w", err)
	}

	return creator.Path(), nil
}
