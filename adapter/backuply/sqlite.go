package backuply

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "modernc.org/sqlite" // pure-Go SQLite, CGO-free
)

// sqliteInspector reads Backuply's internal SQLite databases strictly read-only.
//
// The spec forbids writing to Backuply's SQLite files. We open with
// mode=ro&immutable=1 so SQLite cannot create journal/WAL files, and copy the
// file to a temp location if it is locked (Windows sharing, or WAL busy).
type sqliteInspector struct {
	path string
}

type jobColumn int

const (
	colName jobColumn = iota
	colEnabled
	colSpec
)

// inspectJobs reads jobs from a Backuply SQLite database, tolerating schema
// changes: it discovers the jobs table by name and reads whichever of the
// common columns exist.
func (s *sqliteInspector) inspectJobs(ctx context.Context) ([]map[string]any, error) {
	if s.path == "" {
		return nil, ErrNotConfigured
	}
	if _, err := os.Stat(s.path); err != nil {
		return nil, fmt.Errorf("backuply: sqlite path %s: %w", s.path, err)
	}
	dsn := "file:" + s.path + "?mode=ro&immutable=1&_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	if err := db.PingContext(ctx); err != nil {
		// WAL/lock on Windows: try a read-only temp copy.
		return s.inspectCopy(ctx)
	}
	return s.readTables(ctx, db)
}

func (s *sqliteInspector) inspectCopy(ctx context.Context) ([]map[string]any, error) {
	src, err := os.Open(s.path)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	tmp, err := os.CreateTemp("", "backuply-ro-*.sqlite")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.ReadFrom(src); err != nil {
		tmp.Close()
		return nil, err
	}
	tmp.Close()
	db, err := sql.Open("sqlite", "file:"+tmpPath+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return s.readTables(ctx, db)
}

func (s *sqliteInspector) readTables(ctx context.Context, db *sql.DB) ([]map[string]any, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		return nil, fmt.Errorf("backuply: list sqlite tables: %w", err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var jobsTable string
	for _, t := range tables {
		lower := strings.ToLower(t)
		if strings.Contains(lower, "job") {
			jobsTable = t
			break
		}
	}
	if jobsTable == "" {
		return nil, nil
	}

	// Discover columns safely (table name comes from sqlite_master).
	colRows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%q)`, jobsTable))
	if err != nil {
		return nil, err
	}
	columns := map[string]bool{}
	for colRows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := colRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			colRows.Close()
			return nil, err
		}
		columns[strings.ToLower(name)] = true
	}
	if err := colRows.Err(); err != nil {
		colRows.Close()
		return nil, err
	}
	colRows.Close()

	selectCols := []string{}
	for _, cand := range []string{"name", "job_name", "enabled", "active", "status", "schedule", "type", "backup_type", "backup_method", "backup_server", "backup_path", "users", "last_run", "last_backup", "updated_at", "created_at"} {
		if columns[cand] {
			selectCols = append(selectCols, fmt.Sprintf("%q", cand))
		}
	}
	if len(selectCols) == 0 {
		return nil, nil
	}

	q := fmt.Sprintf(`SELECT %s FROM %q LIMIT 500`, strings.Join(selectCols, ", "), jobsTable)
	jrows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("backuply: read jobs table: %w", err)
	}
	defer jrows.Close()
	cols, err := jrows.Columns()
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for jrows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := jrows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case []byte:
				row[strings.ToLower(c)] = string(v)
			default:
				row[strings.ToLower(c)] = v
			}
		}
		out = append(out, row)
	}
	return out, jrows.Err()
}
