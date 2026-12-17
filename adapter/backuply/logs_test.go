package backuply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadLogFileSafeAllowlistAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.log")
	if err := os.WriteFile(outside, []byte("SECRET-OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "error_log.log"), []byte("line1\nline2\u0000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked.log")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not a log"), 0o644); err != nil {
		t.Fatal(err)
	}

	tail, _, _, truncated, ok := ReadLogFileSafe(dir, "error_log.log")
	if !ok || truncated || tail != "line1\nline2" {
		t.Fatalf("error_log.log = %q ok=%v truncated=%v", tail, ok, truncated)
	}
	for _, bad := range []string{"linked.log", "../secret.log", "sub/error_log.log", "notes.txt", "..log", ""} {
		if _, _, _, _, ok := ReadLogFileSafe(dir, bad); ok {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestReadLogFileSafeTruncatesTail(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("FIRST-LINE-SHOULD-BE-DROPPED\n")
	line := strings.Repeat("x", 100) + "\n"
	for i := 0; i < 400; i++ {
		b.WriteString(line)
	}
	if err := os.WriteFile(filepath.Join(dir, "admin_backup.log"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tail, size, _, truncated, ok := ReadLogFileSafe(dir, "admin_backup.log")
	if !ok || !truncated || size < maxLogTailBytes {
		t.Fatalf("ok=%v truncated=%v size=%d", ok, truncated, size)
	}
	if strings.Contains(tail, "FIRST-LINE-SHOULD-BE-DROPPED") {
		t.Fatal("old head must not be in the tail")
	}
	if n := len(strings.Split(tail, "\n")); n > maxLogTailLines || n == 0 {
		t.Fatalf("tail lines = %d", n)
	}
	if len(tail) > maxLogTailBytes {
		t.Fatalf("tail bytes = %d", len(tail))
	}
}

func TestCollectLogsListsOnlyRegularLogs(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"error_log.log", "admin_backup.log", "task_db.log"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("ok\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := NewReal(Options{LogDir: dir})
	logs, err := r.collectLogs(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(logs) != 3 {
		t.Fatalf("logs = %d: %+v", len(logs), logs)
	}
	for _, l := range logs {
		if !strings.HasSuffix(l.Name, ".log") || l.Tail != "ok" {
			t.Fatalf("unexpected log entry %+v", l)
		}
	}
}
