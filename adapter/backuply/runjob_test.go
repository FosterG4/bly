package backuply

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunJobInvokesBackupPerUser(t *testing.T) {
	var calls []string
	exec := func(_ context.Context, _ string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		switch {
		case joined == "--api act=backup":
			return `{"list_autobackup_crons":[{"schedule_id":"sid1","backup_name":"J1","backup_server":"Local (/backup)","type":"full","selected_users":"all","weekly_schedule":"{'days': '0'}"}],"backup_servers":{}}`, "", nil
		case joined == "--list_accounts --json":
			return `[{"username":"alice","status":"Active","backups_count":1},{"username":"bob","status":"Active","backups_count":2}]`, "", nil
		case strings.HasPrefix(joined, "--backup "):
			return "Full Backup process completed for the account", "", nil
		}
		return "", "", errors.New("unexpected command: " + joined)
	}
	r := NewReal(Options{Exec: exec})
	out, err := r.RunJob(context.Background(), "J1")
	if err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if !strings.Contains(out, "Full Backup process completed") {
		t.Fatalf("output = %q", out)
	}
	var backups []string
	for _, c := range calls {
		if strings.HasPrefix(c, "--backup ") {
			backups = append(backups, c)
		}
	}
	if len(backups) != 2 {
		t.Fatalf("backup calls = %d: %v", len(backups), backups)
	}
	for i, user := range []string{"alice", "bob"} {
		c := backups[i]
		for _, want := range []string{"--user=" + user, "--type=full", "--admin_backup=1", "--schedule_id=sid1", "--schedule_type=weekly", "--auto=1"} {
			if !strings.Contains(c, want) {
				t.Errorf("call %d missing %q: %s", i, want, c)
			}
		}
	}

	// Unknown job -> error, no backup invocation.
	if _, err := r.RunJob(context.Background(), "missing"); err == nil {
		t.Fatal("missing job must fail")
	}
	// Unsafe job name is rejected at the adapter boundary too.
	if _, err := r.RunJob(context.Background(), "-danger"); err == nil {
		t.Fatal("empty/unsafe job must fail")
	}
}

func TestRunJobSelectedUsersAndType(t *testing.T) {
	var backupCalls []string
	exec := func(_ context.Context, _ string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "--api act=backup":
			return `{"list_autobackup_crons":{"0":{"schedule_id":"sid2","backup_name":"J2","backup_server":"Local (/backup)","type":"home","selected_users":["carol"],"daily_schedule":"{'cron': '0 2 * * *'}"}},"backup_servers":{}}`, "", nil
		case strings.HasPrefix(joined, "--backup "):
			backupCalls = append(backupCalls, joined)
			return "ok", "", nil
		}
		return "", "", errors.New("unexpected command: " + joined)
	}
	r := NewReal(Options{Exec: exec})
	if _, err := r.RunJob(context.Background(), "J2"); err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if len(backupCalls) != 1 {
		t.Fatalf("backup calls = %v", backupCalls)
	}
	for _, want := range []string{"--user=carol", "--type=home", "--schedule_id=sid2", "--schedule_type=daily", "--auto=1"} {
		if !strings.Contains(backupCalls[0], want) {
			t.Errorf("missing %q in %s", want, backupCalls[0])
		}
	}
	if strings.Contains(backupCalls[0], "--user=alice") {
		t.Errorf("selected_users must restrict users: %s", backupCalls[0])
	}
}
