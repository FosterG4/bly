package backuply

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testCronLine = `00 00 * * 0 root /usr/local/backuply/bin/php /usr/local/backuply/cli.php --admin_enduser_backup --backup=1 --auto=1 --type=full --backup_method=compressed --backup_server=-1 --local_backup_path=/backup --max_bg_process=3 --retry_limit=3 --all_users=1  --rotation_limit=2  --schedule_id=5vEn2kLV --schedule_type=weekly >> /var/backuply/logs/admin_enduser_backup.log 2>&1`

func TestParseCronJobArgs(t *testing.T) {
	argv, err := ParseCronJobArgs("# comment\n"+testCronLine+"\n", "5vEn2kLV")
	if err != nil {
		t.Fatalf("ParseCronJobArgs: %v", err)
	}
	joined := strings.Join(argv, " ")
	for _, want := range []string{"--admin_enduser_backup", "--backup=1", "--auto=1", "--type=full", "--backup_method=compressed", "--backup_server=-1", "--local_backup_path=/backup", "--schedule_id=5vEn2kLV", "--schedule_type=weekly"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %v", want, argv)
		}
	}
	if strings.Contains(joined, ">>") || strings.Contains(joined, "admin_enduser_backup.log") {
		t.Errorf("redirection leaked into argv: %v", argv)
	}

	// Different schedule -> not found.
	if _, err := ParseCronJobArgs(testCronLine, "OTHER"); err == nil {
		t.Error("unknown schedule must fail")
	}
	// Unknown flag is refused.
	bad := strings.Replace(testCronLine, "--auto=1", "--evil=1", 1)
	if _, err := ParseCronJobArgs(bad, "5vEn2kLV"); err == nil {
		t.Error("unknown cron flag must be refused")
	}
	// Shell metacharacters in a value are refused.
	bad2 := strings.Replace(testCronLine, "--schedule_type=weekly", "--schedule_type=weekly;rm", 1)
	if _, err := ParseCronJobArgs(bad2, "5vEn2kLV"); err == nil {
		t.Error("metacharacter value must be refused")
	}
	// Trailing stray token after cli.php is refused.
	bad3 := strings.Replace(testCronLine, "--schedule_type=weekly", "--schedule_type=weekly root", 1)
	if _, err := ParseCronJobArgs(bad3, "5vEn2kLV"); err == nil {
		t.Error("stray token must be refused")
	}
}

func TestRunJobReplaysCronLine(t *testing.T) {
	cronDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cronDir, "backuply_admin_autobackups"), []byte(testCronLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Symlinked cron file is skipped.
	if err := os.Symlink(filepath.Join(cronDir, "backuply_admin_autobackups"), filepath.Join(cronDir, "backuply_link")); err != nil {
		t.Logf("symlink skipped: %v", err)
	}

	var execCalls []string
	exec := func(_ context.Context, name string, args ...string) (string, string, error) {
		execCalls = append(execCalls, name+" "+strings.Join(args, " "))
		if strings.Join(args, " ") == "--api act=backup" {
			return `{"list_autobackup_crons":[{"schedule_id":"5vEn2kLV","backup_name":"Job 1 test","backup_server":"Local (/backup)","type":"full"}],"backup_servers":{}}`, "", nil
		}
		if name == "/usr/local/backuply/bin/php" && len(args) > 0 && args[0] == "/usr/local/backuply/cli.php" {
			return "Checking storage of the backup location...\nBackup completed", "", nil
		}
		return "", "", errors.New("unexpected command: " + name + " " + strings.Join(args, " "))
	}
	r := NewReal(Options{Exec: exec, CronDir: cronDir})
	out, err := r.RunJob(context.Background(), "Job 1 test")
	if err != nil {
		t.Fatalf("RunJob: %v", err)
	}
	if !strings.Contains(out, "Backup completed") {
		t.Fatalf("output = %q", out)
	}
	found := false
	for _, c := range execCalls {
		if strings.HasPrefix(c, "/usr/local/backuply/bin/php /usr/local/backuply/cli.php --admin_enduser_backup --backup=1") {
			found = true
			if !strings.Contains(c, "--schedule_id=5vEn2kLV") || !strings.Contains(c, "--local_backup_path=/backup") {
				t.Errorf("argv missing expected flags: %s", c)
			}
		}
	}
	if !found {
		t.Fatalf("cron replay not executed: %v", execCalls)
	}

	if _, err := r.RunJob(context.Background(), "no-such-job"); err == nil {
		t.Fatal("missing job must fail")
	}
	if _, err := r.RunJob(context.Background(), "  "); err == nil {
		t.Fatal("empty job name must fail")
	}

	// Job exists but cron line missing -> clear error.
	exec2 := func(_ context.Context, name string, args ...string) (string, string, error) {
		return `{"list_autobackup_crons":[{"schedule_id":"ZZZ","backup_name":"Orphan","backup_server":"Local (/backup)","type":"full"}]}`, "", nil
	}
	r2 := NewReal(Options{Exec: exec2, CronDir: cronDir})
	if _, err := r2.RunJob(context.Background(), "Orphan"); err == nil {
		t.Fatal("job without cron entry must fail")
	}
}
