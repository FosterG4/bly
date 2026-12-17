package backuply

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestDownloadBackupRejectsBadInput(t *testing.T) {
	r := &Real{opts: Options{}.withDefaults()}
	cases := [][3]string{
		{"", "backup.tar.gz", "-1"},
		{"../root", "backup.tar.gz", "-1"},
		{"alice", "../../etc/passwd", "-1"},
		{"alice", "backup.tar.gz;rm -rf /", "-1"},
		{"alice", "backup.tar.gz", "1;id"},
	}
	for _, c := range cases {
		if _, err := r.DownloadBackup(context.Background(), c[0], c[1], c[2]); err == nil {
			t.Errorf("DownloadBackup(%q,%q,%q) accepted bad input", c[0], c[1], c[2])
		}
	}
}

func TestDownloadBackupBadSessionOutput(t *testing.T) {
	r := &Real{opts: Options{
		Whmapi1Bin: "whmapi1", BackuplyCLI: "/usr/local/backuply/cli.php", BackuplyPHP: "php", CronDir: "/etc/cron.d",
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			return `{"metadata":{"result":0},"data":{}}`, "", nil
		},
	}.withDefaults()}
	_, err := r.DownloadBackup(context.Background(), "alice", "backup.tar.gz", "-1")
	if err == nil || !strings.Contains(err.Error(), "create_user_session") {
		t.Fatalf("err = %v, want create_user_session failure", err)
	}
}

func TestFakeDownloadBackup(t *testing.T) {
	f := &Fake{}
	path, err := f.DownloadBackup(context.Background(), "alice", "a.tar.gz", "-1")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	st, err := os.Stat(path)
	if err != nil || st.Size() == 0 {
		t.Fatalf("fake download missing: %v", err)
	}
}
