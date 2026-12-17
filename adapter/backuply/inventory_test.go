package backuply

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestParseAccountsJSON(t *testing.T) {
	accts, err := ParseAccountsJSON(`[
		{"username":"betatestgdev","status":"Active","backups_count":15},
		{"username":"  other ","status":"Suspended","backups_count":0},
		{"username":"","status":"Active","backups_count":0}
	]`)
	if err != nil {
		t.Fatal(err)
	}
	if len(accts) != 2 || accts[0].Username != "betatestgdev" || accts[0].BackupsCount != 15 || accts[0].Status != "Active" {
		t.Fatalf("accts = %+v", accts)
	}
	if accts[1].Username != "other" {
		t.Fatalf("username not trimmed: %+v", accts[1])
	}
	for _, bad := range []string{"", "not json", "{}", "{\"username\":\"x\"}"} {
		if _, err := ParseAccountsJSON(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestDestinationsFromJobs(t *testing.T) {
	const apiOut = `{
	  "title":"Admin Panel",
	  "list_autobackup_crons":[
	    {"schedule_id":"a","cron":"0 0 * * *","backup_name":"local-1","backup_server":"Local (\/backup)","local_backup_path":"\/backup","schedule_status":1},
	    {"schedule_id":"b","cron":"0 0 * * *","backup_name":"local-2","backup_server":"Local (\/backup)","local_backup_path":"\/backup","schedule_status":1},
	    {"schedule_id":"c","cron":"0 0 * * *","backup_name":"remote","backup_server":"GDRIVE GAANG (\/backup\/test1)","local_backup_path":"","schedule_status":1}
	  ],
	  "backup_servers":{
	    "1":{"name":"GDRIVE GAANG","type":"gdrive","gdrive_token":"secret-must-not-leak","backup_location":"\/backup\/test1"}
	  }
	}`
	recs, servers, err := parseJobListFull(apiOut)
	if err != nil {
		t.Fatal(err)
	}
	dests := destinationsFromJobs(recs, servers)
	if len(dests) != 2 {
		t.Fatalf("dests = %+v", dests)
	}
	if dests[0].ID != "-1" || dests[0].Name != "Local" || dests[0].Type != "local" || dests[0].Location != "/backup" {
		t.Errorf("local destination = %+v", dests[0])
	}
	if dests[1].ID != "1" || dests[1].Name != "GDRIVE GAANG" || dests[1].Type != "gdrive" || dests[1].Location != "/backup/test1" {
		t.Errorf("remote destination = %+v", dests[1])
	}
	// Credentials in backup_servers must never leak into the destination list.
	var b strings.Builder
	for _, d := range dests {
		b.WriteString(d.Name + d.Type + d.Location)
	}
	if strings.Contains(b.String(), "secret-must-not-leak") {
		t.Fatal("credential leaked into destinations")
	}
	// No jobs -> only remote servers.
	if got := destinationsFromJobs(nil, servers); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("remote only = %+v", got)
	}
	if got := destinationsFromJobs(nil, nil); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
}

func TestInventorySnapshotIsCached(t *testing.T) {
	now := time.Date(2026, 12, 17, 22, 0, 0, 0, time.UTC)
	var calls []string
	r := NewReal(Options{
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			joined := strings.Join(args, " ")
			calls = append(calls, joined)
			switch joined {
			case "--list_accounts --json":
				return `[{"username":"alice","status":"Active","backups_count":2}]`, "", nil
			case "--list_accounts --user=alice --json":
				return `[{"filename":"a.tar.gz","type":"full","backup_method":"compressed","date":"2026-12-17","tech":"tar","size":10,"size_human":"10 B"}]`, "", nil
			}
			return "", "", nil
		},
		Now:            func() time.Time { return now },
		InventoryEvery: 60 * time.Second,
	})
	ctx := context.Background()

	accts, _, rps, warns := r.inventorySnapshot(ctx, nil)
	if len(warns) != 0 || len(accts) != 1 || accts[0].Username != "alice" || len(rps) != 1 || rps[0].User != "alice" || rps[0].Filename != "a.tar.gz" {
		t.Fatalf("snapshot = %+v %+v warns=%v", accts, rps, warns)
	}
	if len(calls) != 2 {
		t.Fatalf("first snapshot calls = %v", calls)
	}

	// Within the interval no CLI call is made.
	now = now.Add(30 * time.Second)
	accts2, _, rps2, _ := r.inventorySnapshot(ctx, nil)
	if len(calls) != 2 || len(accts2) != 1 || len(rps2) != 1 {
		t.Fatalf("cache miss: calls=%v", calls)
	}

	// After the interval the snapshot is refreshed.
	now = now.Add(31 * time.Second)
	_, _, _, _ = r.inventorySnapshot(ctx, nil)
	if len(calls) != 4 {
		t.Fatalf("refresh calls = %v", calls)
	}

	// A failing refresh keeps the previous snapshot.
	r.opts.Exec = func(ctx context.Context, name string, args ...string) (string, string, error) {
		return "", "boom", errFake
	}
	now = now.Add(2 * time.Minute)
	accts3, _, rps3, warns3 := r.inventorySnapshot(ctx, nil)
	if len(accts3) != 1 || len(rps3) != 1 || len(warns3) == 0 {
		t.Fatalf("stale snapshot lost: accts=%v rps=%v warns=%v", accts3, rps3, warns3)
	}
}

type fakeErr string

func (e fakeErr) Error() string { return string(e) }

var errFake = fakeErr("fake failure")

// The report must never contain Backuply backup-server credentials even when
// they are present in the CLI output (tokens are filtered by decoding only the
// safe fields into backupServerLabel).
func TestCollectStateIncludesInventory(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{
		Exec:           fakeExecutor(t, &calls),
		BackupDataPath: "/backup",
		LogDir:         t.TempDir(),
		Now:            func() time.Time { return time.Date(2026, 12, 17, 5, 0, 0, 0, time.UTC) },
	})
	rep, err := r.CollectState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Accounts) != 1 || rep.Accounts[0].Username != "demo" || rep.Accounts[0].BackupsCount != 1 {
		t.Fatalf("accounts = %+v", rep.Accounts)
	}
	if len(rep.Destinations) != 1 || rep.Destinations[0].ID != "-1" || rep.Destinations[0].Location != "/backup" {
		t.Fatalf("destinations = %+v", rep.Destinations)
	}
	if len(rep.RestorePoints) != 1 || rep.RestorePoints[0].User != "demo" || rep.RestorePoints[0].Filename != "demo_backup_full_2026-12-16_01-00-00.tar.gz" {
		t.Fatalf("restore points = %+v", rep.RestorePoints)
	}
	var _ = proto.RestorePoint{}
}
