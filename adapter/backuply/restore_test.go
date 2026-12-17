package backuply

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRestoreOK(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_full_2026-12-16.tar.gz")
	if err := os.WriteFile(archive, []byte("fake archive bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive+".json", []byte(`{"user":"alice","type":"full"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotArgs []string
	r := NewReal(Options{
		BackupDataPath: dir,
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(joined, "--list_accounts --user=alice --json"):
				return `[{"filename":"alice_backup_full_2026-12-16.tar.gz","type":"full","tech":"tar","size":18}]`, "", nil
			case name == "tar" && len(args) == 2 && args[0] == "tzf":
				gotArgs = args
				return "./\n./backuply-data/\n./public_html/\n", "", nil
			}
			return "", "", errors.New("unexpected: " + name + " " + joined)
		},
	})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !res.Archive || res.Entries != 3 || !res.MetaOK {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.Filename != "alice_backup_full_2026-12-16.tar.gz" {
		t.Fatalf("filename = %q", res.Filename)
	}
	if len(gotArgs) != 2 || gotArgs[0] != "tzf" {
		t.Fatalf("tar args = %v", gotArgs)
	}
}

func TestCheckRestoreMissingArchive(t *testing.T) {
	dir := t.TempDir()
	r := NewReal(Options{
		BackupDataPath: dir,
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			return `[{"filename":"missing.tar.gz","type":"full","tech":"tar"}]`, "", nil
		},
	})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Message, "missing") {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestCheckRestorePicksNewestNotFirst(t *testing.T) {
	dir := t.TempDir()
	newest := "alice_backup_full_2026-12-16_02-08-06.tar.gz"
	older := "alice_backup_full_2026-12-15_23-43-54.tar.gz"
	for _, f := range []string{newest, older} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// list_accounts returns oldest first: the handler must still verify newest.
	r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, bin string, args ...string) (string, string, error) {
		if strings.HasPrefix(strings.Join(args, " "), "--list_accounts") {
			return `[{"filename":"` + older + `","type":"full","backup_method":"compressed","tech":"tar","date":"2026-12-15"},` +
				`{"filename":"` + newest + `","type":"full","backup_method":"compressed","tech":"tar","date":"2026-12-16"}]`, "", nil
		}
		if bin == "tar" {
			return "./\n./file\n", "", nil
		}
		return "", "", errors.New("unexpected")
	}})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Filename != newest {
		t.Fatalf("expected newest %q, got %+v", newest, res)
	}
}

func TestCheckRestoreBadFilenameAndUser(t *testing.T) {
	r := NewReal(Options{BackupDataPath: t.TempDir()})
	if _, err := r.CheckRestore(context.Background(), "../root", ""); err == nil {
		t.Fatal("bad username accepted")
	}
}

func TestCheckRestoreRejectsUnsafeFilenames(t *testing.T) {
	dir := t.TempDir()
	// A real file outside dir that a traversal would reach.
	outside := filepath.Join(filepath.Dir(dir), "outside.tar.gz")
	_ = os.WriteFile(outside, []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "-x.tar.gz"), []byte("x"), 0o600)
	cases := []string{
		"../outside.tar.gz",
		"../../etc/passwd",
		"/etc/passwd",
		"sub/file.tar.gz",
		`..\file.tar.gz`,
		"-x.tar.gz",
		"--checkpoint-action=exec=sh",
		"..",
		".",
		"a..b.tar.gz",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			fileName := name
			execCalled := false
			r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, bin string, args ...string) (string, string, error) {
				if bin == "tar" {
					execCalled = true
				}
				return `[{"filename":` + strconvQuote(fileName) + `,"type":"full","backup_method":"compressed","tech":"tar"}]`, "", nil
			}})
			res, err := r.CheckRestore(context.Background(), "alice", "")
			if err != nil {
				t.Fatal(err)
			}
			if res.OK || execCalled {
				t.Fatalf("unsafe filename %q accepted / tar executed: %+v", name, res)
			}
			if !strings.Contains(res.Message, "suspicious") {
				t.Fatalf("message = %q", res.Message)
			}
		})
	}
}

func strconvQuote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

func TestCheckRestoreRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.tar.gz")
	if err := os.WriteFile(target, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.tar.gz")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		return `[{"filename":"link.tar.gz","type":"full","backup_method":"compressed","tech":"tar"}]`, "", nil
	}})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Message, "symlink") {
		t.Fatalf("symlink accepted: %+v", res)
	}
}

func TestCheckRestoreUnsupportedIncremental(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_inc.tar.gz")
	if err := os.WriteFile(archive, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	tarCalled := false
	r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		if name == "tar" {
			tarCalled = true
		}
		return `[{"filename":"alice_backup_inc.tar.gz","type":"full","backup_method":"incremental_restic","tech":"restic"}]`, "", nil
	}})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.Unsupported || tarCalled {
		t.Fatalf("incremental backup should be unsupported without running tar: %+v tarCalled=%v", res, tarCalled)
	}
	if !strings.Contains(res.Message, "unsupported") {
		t.Fatalf("message = %q", res.Message)
	}
}

func TestCheckRestoreTimeoutIsNotCorrupt(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_full.tar.gz")
	if err := os.WriteFile(archive, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		if name == "list_accounts" || strings.Contains(strings.Join(args, " "), "--list_accounts") {
			return `[{"filename":"alice_backup_full.tar.gz","type":"full","backup_method":"compressed","tech":"tar"}]`, "", nil
		}
		return "", "", context.DeadlineExceeded
	}})
	res, err := r.CheckRestore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !res.TimedOut {
		t.Fatalf("timeout not reported as unverified: %+v", res)
	}
	if strings.Contains(strings.ToLower(res.Message), "corrupt") || !strings.Contains(res.Message, "not verified") {
		t.Fatalf("message = %q", res.Message)
	}
}

func TestCheckRestoreNoBackups(t *testing.T) {
	r := NewReal(Options{BackupDataPath: t.TempDir(), Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		return `[]`, "", nil
	}})
	res, err := r.CheckRestore(context.Background(), "bob", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Message, "no backups") {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRestoreRunsBackuplyCLI(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_full_2026-12-17_21-32-45.tar.gz")
	if err := os.WriteFile(archive, []byte("archive bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	meta := `{"user":"alice","type":"full","backup_method":"compressed","backup_location":"` + dir + `","backup_server_id":-1}`
	if err := os.WriteFile(archive+".json", []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	var restoreArgs []string
	r := NewReal(Options{
		BackupDataPath: dir,
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(joined, "--list_accounts --user=alice --json"):
				return `[{"filename":"alice_backup_full_2026-12-17_21-32-45.tar.gz","type":"full","backup_method":"compressed","date":"2026-12-17","tech":"tar"}]`, "", nil
			case strings.HasPrefix(joined, "--restore "):
				restoreArgs = append([]string(nil), args...)
				return "[21:33:14] Restoring...\n[21:33:14] Restore process completed !\n[21:33:17] Exiting CLI\n", "", nil
			}
			return "", "", errors.New("unexpected: " + name + " " + joined)
		},
	})
	res, err := r.Restore(context.Background(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Filename != "alice_backup_full_2026-12-17_21-32-45.tar.gz" || res.BackupType != "full" || res.BackupMethod != "compressed" {
		t.Fatalf("result = %+v", res)
	}
	if !strings.Contains(res.Message, "restored") || !strings.Contains(res.Output, "Restore process completed") {
		t.Fatalf("message/output = %+v", res)
	}
	want := []string{
		"--restore", "--user=alice", "--filename=alice_backup_full_2026-12-17_21-32-45.tar.gz",
		"--type=full", "--admin_backup=1", "--backup_server=-1", "--backup_method=compressed",
		"--local_backup_path=" + dir,
	}
	if len(restoreArgs) != len(want) {
		t.Fatalf("restore args = %v, want %v", restoreArgs, want)
	}
	for i := range want {
		if restoreArgs[i] != want[i] {
			t.Fatalf("restore arg %d = %q, want %q (all: %v)", i, restoreArgs[i], want[i], restoreArgs)
		}
	}
}

func TestRestoreRequiresCompletionMarker(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_full_2026-12-17.tar.gz")
	if err := os.WriteFile(archive, []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewReal(Options{BackupDataPath: dir, Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		if strings.HasPrefix(joined, "--list_accounts") {
			return `[{"filename":"alice_backup_full_2026-12-17.tar.gz","type":"full","backup_method":"compressed"}]`, "", nil
		}
		return "[21:33:14] Something went wrong silently\n", "", nil
	}})
	res, err := r.Restore(context.Background(), "alice", "")
	if err == nil || !strings.Contains(err.Error(), "did not report completion") {
		t.Fatalf("err = %v res=%+v", err, res)
	}
}

func TestRestoreRejectsRemoteIncrementalMissingAndBadUser(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "alice_backup_full_2026-12-17.tar.gz")
	if err := os.WriteFile(archive, []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	exec := func(ctx context.Context, name string, args ...string) (string, string, error) {
		if strings.HasPrefix(strings.Join(args, " "), "--list_accounts") {
			return `[{"filename":"alice_backup_full_2026-12-17.tar.gz","type":"full","backup_method":"compressed"}]`, "", nil
		}
		return "", "", errors.New("restore must be rejected before executing backuply")
	}
	// remote-stored backup must fail closed
	if err := os.WriteFile(archive+".json", []byte(`{"type":"full","backup_method":"compressed","backup_server_id":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := NewReal(Options{BackupDataPath: dir, Exec: exec})
	if _, err := r.Restore(context.Background(), "alice", ""); err == nil || !strings.Contains(err.Error(), "remote-stored") {
		t.Fatalf("remote err = %v", err)
	}
	// incremental backups are not supported by the adapter
	if err := os.WriteFile(archive+".json", []byte(`{"type":"full","backup_method":"incremental_restic","backup_server_id":-1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Restore(context.Background(), "alice", ""); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("incremental err = %v", err)
	}
	// missing archive
	if err := os.Remove(archive); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Restore(context.Background(), "alice", ""); err == nil {
		t.Fatal("missing archive should fail")
	}
	// invalid username
	if _, err := r.Restore(context.Background(), "bad user", ""); err == nil {
		t.Fatal("bad username should fail")
	}
}
