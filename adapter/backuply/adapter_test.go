package backuply

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestParseVersion(t *testing.T) {
	cases := map[string]string{
		"Backuply Server v1.4.1\n": "1.4.1",
		"Backuply v1.2.6":          "1.2.6",
		"version 1.3":              "1.3",
		"garbage":                  "",
	}
	for in, want := range cases {
		if got := ParseVersion(in); got != want {
			t.Errorf("ParseVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseLicense(t *testing.T) {
	out := `License Type   : Premium
License Status : Active
Licensed To    : host.example.com
Valid Till     : 2027-12-31
Updates Till   : 2027-12-31
`
	lic := ParseLicense(out)
	if lic.Type != "Premium" || lic.Status != "Active" || lic.LicensedTo != "host.example.com" {
		t.Fatalf("unexpected license: %+v", lic)
	}
	if lic.ValidTill != "2027-12-31" || lic.UpdatesTill != "2027-12-31" {
		t.Fatalf("dates not parsed: %+v", lic)
	}
}

func TestParseBackupStatusTable(t *testing.T) {
	out := `USER        JOB            TYPE   STATUS      STARTED              SIZE
demo        daily-full     full   completed   2026-12-16 01:00     1.8 GB
alice       daily-full     full   completed   2026-12-16 01:00     642 MB
bob         daily-full     home   failed      2026-12-16 01:00     -
`
	runs := ParseBackupStatus(out)
	if len(runs) != 3 {
		t.Fatalf("got %d runs, want 3: %+v", len(runs), runs)
	}
	if runs[0].User != "demo" || runs[0].Status != "completed" || runs[0].Size != "1.8 GB" {
		t.Fatalf("unexpected first run: %+v", runs[0])
	}
	if runs[0].StartedAt == nil || runs[0].StartedAt.Hour() != 1 {
		t.Fatalf("started not parsed: %+v", runs[0])
	}
	if runs[2].Status != "failed" {
		t.Fatalf("third run status = %q", runs[2].Status)
	}
	if runs[0].ExternalKey == "" {
		t.Fatal("external key empty")
	}
}

func TestParseBackupStatusJSON(t *testing.T) {
	out := `{"job":"daily-full","user":"demo","status":"completed","started":"2026-12-16T01:00:00Z","finished":"2026-12-16T01:04:12Z","size":"1.8 GB"}`
	runs := ParseBackupStatus(out)
	if len(runs) != 1 || runs[0].User != "demo" || runs[0].Status != "completed" || runs[0].Size != "1.8 GB" {
		t.Fatalf("unexpected JSON runs: %+v", runs)
	}
}

func TestParseTaskDB(t *testing.T) {
	p, r, f := ParseTaskDB("Task database: OK (2 pending, 1 running, 3 failed)")
	if p != 2 || r != 1 || f != 3 {
		t.Fatalf("got %d/%d/%d, want 2/1/3", p, r, f)
	}
}

func TestParseLogErrors(t *testing.T) {
	out := `[2026-12-16 01:00:00] INFO backup completed
[2026-12-16 01:01:00] ERROR Failed to upload to remote
Task database: OK (0 pending, 0 running, 0 failed)
[2026-12-16 01:02:00] FATAL disk full
`
	errs := ParseLogErrors("error_log.log", out, 10)
	if len(errs) != 2 {
		t.Fatalf("got %d errors, want 2: %+v", len(errs), errs)
	}
	if errs[0].Source != "error_log.log" || errs[0].At == nil {
		t.Fatalf("bad first error: %+v", errs[0])
	}
}

func TestParseResticSnapshots(t *testing.T) {
	n, err := ParseResticSnapshots(`[{"id":"a"},{"id":"b"}]`)
	if err != nil || n != 2 {
		t.Fatalf("got n=%d err=%v", n, err)
	}
	if _, err := ParseResticSnapshots("not json"); err == nil {
		t.Fatal("expected error")
	}
}

// fakeExecutor emulates the backuply CLI for CollectState tests.
func fakeExecutor(t *testing.T, calls *[][]string) ExecFunc {
	t.Helper()
	return func(ctx context.Context, name string, args ...string) (string, string, error) {
		*calls = append(*calls, append([]string{name}, args...))
		joined := strings.Join(args, " ")
		switch {
		case joined == "-v":
			return "Backuply Server v1.4.1\n", "", nil
		case joined == "-l":
			return "License Type : Premium\nLicense Status : Active\nValid Till : 2027-12-31\n", "", nil
		case joined == "--backup_status":
			return "USER JOB TYPE STATUS STARTED SIZE\ndemo daily-full full completed 2026-12-16 01:00 1.8 GB\n", "", nil
		case joined == "--backup_status --all --json":
			return `{"summary":{"successful":1},"tasks":{"successful":[{"actid":3,"action":"creating_backup_demo","status_txt":"Completed","started":1797378234,"ended":1797378242,"status":100,"display_user":"demo","status_label":"SUCCESS"}]}}`, "", nil
		case joined == "--check_task_db":
			return "Task database: OK (0 pending, 0 running, 1 failed)\n", "", nil
		case joined == "--list_accounts --json":
			return `[{"username":"demo","status":"Active","backups_count":1}]`, "", nil
		case joined == "--list_accounts --user=demo --json":
			return `[{"filename":"demo_backup_full_2026-12-16_01-00-00.tar.gz","type":"full","backup_method":"compressed","date":"2026-12-16","tech":"tar","size":1024,"size_human":"1.00 KB"}]`, "", nil
		case joined == "--api act=backup":
			return `{"title":"Admin Panel","list_autobackup_crons":{"1":{"schedule_id":"uPWzBnq2","cron":"30 2 * * *","backup_name":"gbtest1","backup_method":"compressed","backup_server":"Local (\/backup)","type":"full","local_backup_path":"\/backup","selected_users":"all","schedule_status":1}}}`, "", nil
		case joined == "--api act=settings":
			return `{"soft_email":"ops@example.test","timezone":"Asia\/Jakarta","off":0,"mail_pass":"MUST-NOT-LEAK"}`, "", nil
		case joined == "--api act=email":
			return `{"mail":1,"mail_server":"smtp.example.test","webhook_slack":"https://hooks.example/x","webhook_pushbullet_token":"MUST-NOT-LEAK"}`, "", nil
		case joined == "--api act=tasks":
			return `{"num_res":2,"tasks":{"101":{"actid":101,"user":"demo","action":"creating_backup_demo","status_txt":"Completed","progress":100,"started":1797378234,"ended":1797378242,"logs":"ok"},"102":{"action":"restore_demo","status_txt":"Running","progress":50,"started":1797378300}}}`, "", nil
		case strings.HasPrefix(joined, "--api act=add_backup"):
			return `{"title":"Admin Panel","done":{"msg":"Backup schedule added succesfully"}}`, "", nil
		case strings.HasPrefix(joined, "--api act=backup update_status=1"):
			return `{"title":"Admin Panel","done":{"msg":"Scheduled backup updated succesfully"}}`, "", nil
		case strings.HasPrefix(joined, "--api act=backup remove_schedule=1"):
			return `{"title":"Admin Panel","done":{"msg":"Scheduled backup removed succesfully"}}`, "", nil
		case strings.Contains(joined, "--refresh-license"):
			return "license refreshed\n", "", nil
		case strings.Contains(joined, "--update"):
			return "updated\n", "", nil
		case strings.HasPrefix(joined, "--backup --user="):
			return "backup started\n", "", nil
		case name == "restic" && len(args) >= 3 && args[2] == "snapshots":
			return `[{"id":"s1"}]`, "", nil
		case name == "restic" && len(args) >= 3 && args[2] == "check":
			return "no errors were found", "", nil
		default:
			return "", "", errors.New("unexpected command: " + name + " " + joined)
		}
	}
}

func TestCollectState(t *testing.T) {
	var calls [][]string
	now := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	r := NewReal(Options{
		Exec:           fakeExecutor(t, &calls),
		BackupDataPath: "/backup",
		ResticRepo:     "/repo",
		Now:            func() time.Time { return now },
		LogDir:         t.TempDir(),
	})
	rep, err := r.CollectState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Inventory.BackuplyVersion != "1.4.1" {
		t.Fatalf("version = %q", rep.Inventory.BackuplyVersion)
	}
	if rep.Inventory.License.Status != "Active" {
		t.Fatalf("license = %+v", rep.Inventory.License)
	}
	if len(rep.BackupRuns) != 1 || rep.BackupRuns[0].User != "demo" {
		t.Fatalf("runs = %+v", rep.BackupRuns)
	}
	if rep.Restic == nil || !rep.Restic.Ok || rep.Restic.Snapshots != 1 {
		t.Fatalf("restic = %+v", rep.Restic)
	}
	if len(rep.Warnings) != 0 {
		t.Fatalf("warnings: %v", rep.Warnings)
	}
	// Ensure the backuply CLI was called with argv, not a shell string.
	for _, c := range calls {
		if c[0] == "backuply" && strings.Contains(strings.Join(c, " "), ";") {
			t.Fatalf("suspicious shell metacharacters in argv: %v", c)
		}
	}
}

func TestBackupNowArgs(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{
		Exec:           fakeExecutor(t, &calls),
		BackupDataPath: "/backup/data",
	})
	out, err := r.BackupNow(context.Background(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if out != "backup started" {
		t.Fatalf("out = %q", out)
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %v", calls)
	}
	got := calls[0]
	want := []string{
		"backuply", "--backup", "--user=alice", "--type=full", "--admin_backup=1",
		"--backup_method=compressed", "--backup_server=-1", "--local_backup_path=/backup/data",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %v, want %v", got, want)
	}
}

func TestBackupNowRejectsBadUser(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: fakeExecutor(t, &calls)})
	for _, u := range []string{"", "a b", "a;rm -rf /", "../x", "a|b"} {
		if _, err := r.BackupNow(context.Background(), u); err == nil {
			t.Fatalf("expected rejection for %q", u)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("command executed for invalid user: %v", calls)
	}
}

// Live Backuply 1.3.8 exits 0 when the account does not exist and prints
// "Skipping backup"; that must fail so no phantom success is recorded.
func TestBackupNowSkippedMissingUserIsError(t *testing.T) {
	r := NewReal(Options{Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		return "[ - - Thu Dec 17 22:04:18 2026] User nosuchuser does not exist on this server. Skipping backup.\n", "", nil
	}})
	out, err := r.BackupNow(context.Background(), "nosuchuser")
	if err == nil || !strings.Contains(err.Error(), "skipped") {
		t.Fatalf("err = %v out=%q", err, out)
	}
}

func TestApplyJobUsesJobCLI(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: fakeExecutor(t, &calls)})
	out, err := r.ApplyJob(context.Background(), map[string]any{
		"job_name": "daily-full", "backup_method": "compressed", "backup_type": "full",
		"backup_path": "/backup", "schedule": "daily", "minute": "30", "hour": "2",
	})
	if err != nil {
		t.Fatalf("ApplyJob: %v", err)
	}
	if !strings.Contains(out, "created") {
		t.Fatalf("unexpected output: %q", out)
	}
	// First call lists jobs, second creates the new schedule.
	if len(calls) != 2 {
		t.Fatalf("calls = %v", calls)
	}
	add := strings.Join(calls[1], " ")
	for _, want := range []string{"--api", "act=add_backup", "schedule_backup=1", "backup_name=daily-full", "schedule_type=daily", "minute=30", "hour=2"} {
		if !strings.Contains(add, want) {
			t.Errorf("add_backup args missing %q: %s", want, add)
		}
	}
}

func TestApplyJobEditsExistingByName(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: fakeExecutor(t, &calls)})
	// The mock list contains gbtest1; applying that name must use edit_backup_schedule=1.
	out, err := r.ApplyJob(context.Background(), map[string]any{"job_name": "gbtest1", "backup_method": "compressed", "backup_type": "full"})
	if err != nil {
		t.Fatalf("ApplyJob: %v", err)
	}
	if !strings.Contains(out, "updated") {
		t.Fatalf("unexpected output: %q", out)
	}
	add := strings.Join(calls[1], " ")
	if !strings.Contains(add, "edit_backup_schedule=1") {
		t.Fatalf("expected edit back key: %s", add)
	}
}

// Backuply 1.3.8 ignores selected_users/all_users for scheduled jobs and
// always stores "all". Applying a template with users must report that the
// selection was not applied instead of claiming success.
func TestApplyJobReportsIgnoredUserSelection(t *testing.T) {
	var listCalls int
	exec := func(ctx context.Context, name string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "--api act=backup":
			listCalls++
			// First call (lookup) sees no matching job; second (verify) sees
			// the job Backuply stored with selected_users=all.
			if listCalls == 1 {
				return `{"title":"Admin Panel","list_autobackup_crons":{}}`, "", nil
			}
			return `{"title":"Admin Panel","list_autobackup_crons":{"0":{"schedule_id":"x","cron":"0 0 * * *","backup_name":"u1","selected_users":"all","schedule_status":1}}}`, "", nil
		case strings.HasPrefix(joined, "--api act=add_backup"):
			return `{"title":"Admin Panel","done":{"msg":"Backup schedule added succesfully"}}`, "", nil
		}
		return "", "", errors.New("unexpected: " + name + " " + joined)
	}
	r := NewReal(Options{Exec: exec})
	_, err := r.ApplyJob(context.Background(), map[string]any{
		"job_name": "u1", "backup_method": "compressed", "backup_type": "full", "users": "sample1",
	})
	if err == nil || !strings.Contains(err.Error(), "selected_users") {
		t.Fatalf("expected ignored-user error, got %v", err)
	}
}

func TestUsersEqual(t *testing.T) {
	if !usersEqual("b, a", "a,b") {
		t.Fatal("order-insensitive comparison failed")
	}
	if usersEqual("a", "all") {
		t.Fatal("all must differ from a user list")
	}
}

// If the post-apply job listing fails, the apply still happened but the
// per-user selection could not be verified; the result must say so instead of
// reporting a clean success.
func TestApplyJobReportsUnverifiedUserSelection(t *testing.T) {
	var listCalls int
	exec := func(ctx context.Context, name string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "--api act=backup":
			listCalls++
			if listCalls == 1 {
				return `{"title":"Admin Panel","list_autobackup_crons":{}}`, "", nil
			}
			return "", "temporary failure", errors.New("exit status 1")
		case strings.HasPrefix(joined, "--api act=add_backup"):
			return `{"title":"Admin Panel","done":{"msg":"Backup schedule added succesfully"}}`, "", nil
		}
		return "", "", errors.New("unexpected: " + name + " " + joined)
	}
	r := NewReal(Options{Exec: exec})
	out, err := r.ApplyJob(context.Background(), map[string]any{
		"job_name": "u1", "backup_method": "compressed", "backup_type": "full", "users": "sample1",
	})
	if err != nil {
		t.Fatalf("apply itself succeeded, unexpected error: %v", err)
	}
	if !strings.Contains(out, "could not be verified") {
		t.Fatalf("expected unverified warning in output, got %q", out)
	}
}

// selected_users may come back as a JSON array rather than a comma string.
func TestSelectedUsersValueHandlesArray(t *testing.T) {
	if got := selectedUsersValue([]any{"b", "a"}); got != "b,a" {
		t.Fatalf("got %q", got)
	}
	if !usersEqual(selectedUsersValue([]any{"b", "a"}), "a,b") {
		t.Fatal("array form did not match")
	}
	if got := selectedUsersValue(nil); got != "" {
		t.Fatalf("nil -> %q", got)
	}
	if got := selectedUsersValue("all"); got != "all" {
		t.Fatalf("string -> %q", got)
	}
}

func TestSetJobEnabledAndDeleteByRecordKey(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: fakeExecutor(t, &calls)})
	if _, err := r.SetJobEnabled(context.Background(), "gbtest1", false); err != nil {
		t.Fatalf("SetJobEnabled: %v", err)
	}
	toggle := strings.Join(calls[len(calls)-1], " ")
	if !strings.Contains(toggle, "update_status=1 do=0 schedule_id=1") {
		t.Fatalf("toggle args = %s", toggle)
	}
	if _, err := r.DeleteJob(context.Background(), "gbtest1"); err != nil {
		t.Fatalf("DeleteJob: %v", err)
	}
	del := strings.Join(calls[len(calls)-1], " ")
	if !strings.Contains(del, "remove_schedule=1 delete_record=1") {
		t.Fatalf("delete args = %s", del)
	}
}

func TestRefreshLicenseAndUpdate(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: fakeExecutor(t, &calls)})
	if _, err := r.RefreshLicense(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0][1] != "--refresh-license" || calls[1][1] != "--update" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestFakeAdapter(t *testing.T) {
	f := NewFake()
	ctx := context.Background()
	if _, err := f.ApplyJob(ctx, map[string]any{"job_name": "daily-full"}); err != nil {
		t.Fatal(err)
	}
	rep, err := f.CollectState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Jobs) != 1 || rep.Jobs[0].Name != "daily-full" {
		t.Fatalf("jobs = %+v", rep.Jobs)
	}
	if _, err := f.BackupNow(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	rep, _ = f.CollectState(ctx)
	if len(rep.BackupRuns) != 1 || rep.BackupRuns[0].User != "alice" {
		t.Fatalf("runs = %+v", rep.BackupRuns)
	}
	if _, err := f.SetJobEnabled(ctx, "daily-full", false); err != nil {
		t.Fatal(err)
	}
	rep, _ = f.CollectState(ctx)
	if rep.Jobs[0].Enabled == nil || *rep.Jobs[0].Enabled {
		t.Fatalf("job should be disabled: %+v", rep.Jobs[0])
	}
	f.FailSave = true
	if _, err := f.ApplyJob(ctx, map[string]any{"job_name": "x"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v", err)
	}
	res, err := f.CheckRestore(ctx, "alice", "")
	if err != nil || !res.OK || res.Filename == "" {
		t.Fatalf("fake restore check: %+v err=%v", res, err)
	}
	res, err = f.CheckRestore(ctx, "alice", "missing.tar.gz")
	if err != nil || res.OK {
		t.Fatalf("fake missing archive should fail: %+v err=%v", res, err)
	}
	rr, err := f.Restore(ctx, "alice", "")
	if err != nil || rr.Filename == "" || !strings.Contains(rr.Message, "restored") {
		t.Fatalf("fake restore: %+v err=%v", rr, err)
	}
	if _, err := f.Restore(ctx, "alice", "missing.tar.gz"); err == nil {
		t.Fatal("fake restore of a missing archive should fail")
	}
}

func TestCanonicalCommandBytes(t *testing.T) {
	at := time.Unix(1700000000, 0)
	b := proto.CanonicalCommandBytes("cmd1", "srv1", "backup_now", []byte(`{"user":"alice"}`), at)
	if !strings.Contains(string(b), "cmd1\nsrv1\nbackup_now\n{\"user\":\"alice\"}\n1700000000") {
		t.Fatalf("canonical bytes = %q", b)
	}
	// Deterministic across calls.
	b2 := proto.CanonicalCommandBytes("cmd1", "srv1", "backup_now", []byte(`{"user":"alice"}`), at)
	if string(b) != string(b2) {
		t.Fatal("canonical bytes not deterministic")
	}
}

// Live Backuply 1.3.8 on cPanel/WHM: jobs created in the web UI keep the cron
// under weekly_schedule.cron and remote backup servers are printed as
// "<NAME> (<path>)" labels. Both must be normalised or drift cannot compare
// them (schedule blind spot, false backup_server mismatch).
func TestParseJobListUIScheduleShapeAndRemoteServer(t *testing.T) {
	const apiOut = `{
	  "title":"Admin Panel",
	  "list_autobackup_crons":[
	    {"schedule_id":"5vEn2kLV","hour":"00","minute":"00","weekly_schedule":{"days":"0","rotation_limit":"2","cron":"00 00 * * 0"},"backup_name":"Job 1 test","slug":"job-1-test","backup_method":"compressed","backup_server":"Local (\/backup)","type":"full","selected_users":"all","local_backup_path":"\/backup","retry_limit":3,"schedule_status":1},
	    {"schedule_id":"WOQLEMfK","hour":"00","minute":"00","weekly_schedule":{"days":"0","rotation_limit":"2","cron":"00 00 * * 0"},"backup_name":"Job 2 test","slug":"job-2-test","backup_method":"compressed","backup_server":"GDRIVE GAANG (\/backup\/test1)","type":"full","selected_users":"all","local_backup_path":"","retry_limit":3,"schedule_status":0}
	  ],
	  "backup_servers":{"1":{"name":"GDRIVE GAANG","type":"gdrive","gdrive_token":"secret-must-not-leak"}}
	}`
	recs, err := parseJobList(apiOut)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("got %d records, want 2", len(recs))
	}
	j1, j2 := recs[0], recs[1]
	if j1.Spec["cron"] != "00 00 * * 0" {
		t.Errorf("UI-created job cron not lifted: %v", j1.Spec["cron"])
	}
	if j1.BackupServerID != "-1" || j1.Spec["backup_server"] != "-1" {
		t.Errorf("local server label not normalised: id=%q spec=%v", j1.BackupServerID, j1.Spec["backup_server"])
	}
	if j2.BackupServerID != "1" || j2.Spec["backup_server"] != "1" {
		t.Errorf("remote server label not resolved to id: id=%q spec=%v", j2.BackupServerID, j2.Spec["backup_server"])
	}
	if j2.Enabled {
		t.Error("schedule_status 0 should report enabled=false")
	}
	// Secrets in backup_servers (tokens) must never reach the report.
	if strings.Contains(MarshalJSONString(j2.Spec), "secret-must-not-leak") {
		t.Fatal("backup server credential leaked into job spec")
	}

	// CollectState must report the resolved id, not the display label.
	exec := func(_ context.Context, _ string, args ...string) (string, string, error) {
		switch strings.Join(args, " ") {
		case "-v":
			return "1.3.8\n", "", nil
		case "-l":
			return "Type : Premium\n", "", nil
		case "--backup_status --all --json":
			return `{"summary":{},"tasks":{}}`, "", nil
		case "--check_task_db":
			return "OK\n", "", nil
		case "--api act=backup":
			return apiOut, "", nil
		case "--api act=settings":
			return `{"soft_email":"ops@example.test","timezone":"UTC"}`, "", nil
		case "--api act=email":
			return `{"mail":1}`, "", nil
		case "--api act=tasks":
			return `{"num_res":1,"tasks":{"7":{"actid":7,"action":"creating_backup_demo","status_txt":"Completed","progress":100}}}`, "", nil
		}
		return "", "", errors.New("unexpected command: " + strings.Join(args, " "))
	}
	r := NewReal(Options{Exec: exec, LogDir: t.TempDir(), Now: time.Now})
	rep, err := r.CollectState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got1, got2 string
	for _, j := range rep.Jobs {
		switch j.Name {
		case "Job 1 test":
			got1 = fmt.Sprint(j.Spec["backup_server"])
		case "Job 2 test":
			got2 = fmt.Sprint(j.Spec["backup_server"])
			if c := fmt.Sprint(j.Spec["cron"]); c != "00 00 * * 0" {
				t.Errorf("CollectState cron = %q, want 00 00 * * 0", c)
			}
		}
	}
	if got1 != "-1" || got2 != "1" {
		t.Errorf("CollectState backup_server ids = %q, %q; want -1, 1", got1, got2)
	}
	if got := fmt.Sprint(rep.Settings["soft_email"]); got != "ops@example.test" {
		t.Errorf("CollectState settings soft_email = %q", got)
	}
	if len(rep.Tasks) != 1 || rep.Tasks[0].ActID != "7" || rep.TasksTotal != 1 {
		t.Errorf("CollectState tasks = %+v total=%d", rep.Tasks, rep.TasksTotal)
	}
}
