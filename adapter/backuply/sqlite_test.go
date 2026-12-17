package backuply

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// The SQLite fallback is read-only over Backuply's own database. Create a
// small stand-in database, read it, and confirm no journal/WAL files appear
// next to it (immutable mode must never write).
func TestSQLiteFallbackReadsJobsReadOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "backups.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE jobs (id INTEGER PRIMARY KEY, name TEXT, enabled INTEGER, schedule TEXT, backup_path TEXT, last_run TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO jobs (name, enabled, schedule, backup_path, last_run) VALUES ('daily', 1, '0 0 * * *', '/backup', '2026-12-16 01:00:00')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadDir(dir)
	insp := &sqliteInspector{path: path}
	rows, err := insp.inspectJobs(context.Background())
	if err != nil {
		t.Fatalf("inspectJobs: %v", err)
	}
	if len(rows) != 1 || rows[0]["name"] != "daily" || rows[0]["backup_path"] != "/backup" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	after, _ := os.ReadDir(dir)
	if len(after) != len(before) {
		t.Fatalf("sqlite fallback created files: before=%v after=%v", names(before), names(after))
	}
	job := jobFromSQLite(rows[0])
	if job.Name != "daily" || job.Enabled == nil || !*job.Enabled || job.LastRun == nil {
		t.Fatalf("unexpected job: %+v", job)
	}
	// Missing path -> not configured.
	if _, err := (&sqliteInspector{}).inspectJobs(context.Background()); err == nil {
		t.Fatal("empty path accepted")
	}
}

func names(entries []os.DirEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}
