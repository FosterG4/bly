package backuply

import (
	"strings"
	"testing"
)

func TestParseTasksJSONDict(t *testing.T) {
	raw := `{"num_res":1319,"cur_page":0,"title":"Admin Panel","tasks":{` +
		`"101":{"actid":101,"uuid":"u-101","user":"alice","display_user":"Alice","action":"creating_backup_alice",` +
		`"action_txt":"Creating Backup","status_txt":"Completed","status":100,"progress":100,` +
		`"started":1797516319,"ended":1797516329,"created":1797516300,"logs":"line1\nline2"},` +
		`"102":{"action":"restore_alice","status_txt":"Running","progress":50,"started":"1797516330","logs":""},` +
		`"99":{"actid":"99","action":"purge","status_txt":"Failed","progress":0,"started":"<b> Today </b> at 2:20 am","logs":"x\u0001y"}}}`
	tasks, total := ParseTasksJSON([]byte(raw), 50)
	if total != 1319 {
		t.Fatalf("total = %d, want 1319", total)
	}
	if len(tasks) != 3 {
		t.Fatalf("len = %d", len(tasks))
	}
	if tasks[0].ActID != "102" || tasks[1].ActID != "101" || tasks[2].ActID != "99" {
		t.Fatalf("order = %s, %s, %s", tasks[0].ActID, tasks[1].ActID, tasks[2].ActID)
	}
	// Timestamps become RFC3339 UTC.
	if tasks[1].Started != "2026-12-17T14:05:19Z" || tasks[1].Ended != "2026-12-17T14:05:29Z" {
		t.Fatalf("times = %q %q", tasks[1].Started, tasks[1].Ended)
	}
	if tasks[0].Started != "2026-12-17T14:05:30Z" || tasks[0].DisplayUser != "" || tasks[0].Logs != "" {
		t.Fatalf("task 102 = %+v", tasks[0])
	}
	if tasks[1].Logs != "line1\nline2" || tasks[1].ActionTxt != "Creating Backup" || tasks[1].StatusTxt != "Completed" {
		t.Fatalf("task 101 = %+v", tasks[1])
	}
	if tasks[2].Started != "Today at 2:20 am" || strings.Contains(tasks[2].Logs, "\u0001") {
		t.Fatalf("task 99 = %+v", tasks[2])
	}

	// Limit keeps the newest ones only.
	limited, _ := ParseTasksJSON([]byte(raw), 2)
	if len(limited) != 2 || limited[0].ActID != "102" || limited[1].ActID != "101" {
		t.Fatalf("limited = %+v", limited)
	}
}

func TestParseTasksJSONListAndBounds(t *testing.T) {
	raw := `{"tasks":[{"actid":"5","action":"a","logs":"` + strings.Repeat("z", 5000) + `"}]}`
	tasks, total := ParseTasksJSON([]byte(raw), 50)
	if len(tasks) != 1 || total != 1 {
		t.Fatalf("tasks=%d total=%d", len(tasks), total)
	}
	if len(tasks[0].Logs) != 3000 {
		t.Fatalf("logs len = %d, want 3000", len(tasks[0].Logs))
	}
	if tasks, total := ParseTasksJSON([]byte("not json"), 50); len(tasks) != 0 || total != 0 {
		t.Fatalf("invalid JSON accepted: %v %d", tasks, total)
	}
}
