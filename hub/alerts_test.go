package main

import (
	"strings"
	"testing"
	"time"
)

func TestPrevCronFire(t *testing.T) {
	loc := time.FixedZone("client", 7*3600)
	now := time.Date(2026, 12, 17, 21, 47, 30, 0, loc) // Thursday

	if got, ok := prevCronFire("* * * * *", now); !ok || !got.Equal(time.Date(2026, 12, 17, 21, 47, 0, 0, loc)) {
		t.Fatalf("* * * * * = %v ok=%v", got, ok)
	}
	if got, ok := prevCronFire("30 3 * * *", now); !ok || !got.Equal(time.Date(2026, 12, 17, 3, 30, 0, 0, loc)) {
		t.Fatalf("daily 03:30 = %v ok=%v", got, ok)
	}
	// Before today's 03:30 the previous fire is yesterday's.
	early := time.Date(2026, 12, 17, 2, 10, 0, 0, loc)
	if got, ok := prevCronFire("30 3 * * *", early); !ok || !got.Equal(time.Date(2026, 12, 16, 3, 30, 0, 0, loc)) {
		t.Fatalf("daily 03:30 early = %v ok=%v", got, ok)
	}
	// Weekly Sunday 00:00; Thursday -> previous Sunday the 13th.
	if got, ok := prevCronFire("0 0 * * 0", now); !ok || !got.Equal(time.Date(2026, 12, 13, 0, 0, 0, 0, loc)) {
		t.Fatalf("weekly sunday = %v ok=%v", got, ok)
	}
	// Sunday may be written as 7.
	if got, ok := prevCronFire("0 0 * * 7", now); !ok || !got.Equal(time.Date(2026, 12, 13, 0, 0, 0, 0, loc)) {
		t.Fatalf("weekly sunday(7) = %v ok=%v", got, ok)
	}
	// Step values.
	if got, ok := prevCronFire("*/15 * * * *", now); !ok || !got.Equal(time.Date(2026, 12, 17, 21, 45, 0, 0, loc)) {
		t.Fatalf("*/15 = %v ok=%v", got, ok)
	}
	// Invalid expressions are rejected.
	for _, bad := range []string{"bad cron", "* * *", "61 * * * *", "*/0 * * * *", "* * * * 9"} {
		if _, ok := prevCronFire(bad, now); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestMissedScheduleAlerts(t *testing.T) {
	cfg := defaultAlertConfig()
	now := time.Date(2026, 12, 17, 21, 52, 30, 0, time.UTC)
	servers := []Server{{
		ID: "s1", Name: "whm", Status: "active", LastSeenAt: &now,
		Jobs: []map[string]any{
			{"name": "every-minute", "enabled": true, "spec": map[string]any{"cron": "* * * * *"}},
			{"name": "disabled-job", "enabled": false, "spec": map[string]any{"cron": "* * * * *"}},
			{"name": "weekly", "enabled": true, "spec": map[string]any{"cron": "0 0 * * 0"}},
		},
	}}

	// No successful backup at all -> both enabled jobs missed their schedule.
	got := missedScheduleAlerts(cfg, servers, map[string]*time.Time{}, now)
	if len(got) != 2 {
		t.Fatalf("alerts = %+v", got)
	}
	for _, a := range got {
		if a.Kind != "missed_schedule" || a.Level != "error" {
			t.Fatalf("unexpected alert %+v", a)
		}
	}

	// A successful backup after the last due fire clears every alert.
	recent := now.Add(-30 * time.Second)
	if got := missedScheduleAlerts(cfg, servers, map[string]*time.Time{"s1": &recent}, now); len(got) != 0 {
		t.Fatalf("alerts after a recent success = %+v", got)
	}

	// A success from 10 minutes ago is too old for the every-minute job.
	older := time.Date(2026, 12, 17, 21, 42, 0, 0, time.UTC)
	if got := missedScheduleAlerts(cfg, servers, map[string]*time.Time{"s1": &older}, now); len(got) == 0 {
		t.Fatal("expected missed_schedule for the every-minute job")
	}

	// Offline servers are covered by the heartbeat alert, not this one.
	offline := servers[0]
	offline.LastSeenAt = nil
	if got := missedScheduleAlerts(cfg, []Server{offline}, map[string]*time.Time{}, now); len(got) != 0 {
		t.Fatalf("offline server produced schedule alerts: %+v", got)
	}
}

func TestFailedBackupAlerts(t *testing.T) {
	cfg := defaultAlertConfig()
	now := time.Date(2026, 12, 17, 21, 50, 0, 0, time.UTC)
	servers := []Server{{ID: "s1", Name: "whm", Status: "active"}}
	failed := map[string]failedRun{
		"s1": {User: "bob", Message: "ERR: disk full\nmore detail", At: now.Add(-5 * time.Minute)},
	}
	got := failedAlertsFrom(cfg, servers, map[string]*time.Time{}, failed, now)
	if len(got) != 1 || got[0].Kind != "failed_backup" || got[0].Level != "error" {
		t.Fatalf("alerts = %+v", got)
	}
	if !strings.Contains(got[0].Message, "disk full") || strings.Contains(got[0].Message, "more detail") {
		t.Fatalf("message = %q", got[0].Message)
	}

	// A later successful backup clears the failure.
	okAt := now.Add(-time.Minute)
	if got := failedAlertsFrom(cfg, servers, map[string]*time.Time{"s1": &okAt}, failed, now); len(got) != 0 {
		t.Fatalf("cleared failure still alerts: %+v", got)
	}
	// Failures older than the window expire.
	stale := map[string]failedRun{"s1": {User: "bob", At: now.Add(-48 * time.Hour)}}
	if got := failedAlertsFrom(cfg, servers, map[string]*time.Time{}, stale, now); len(got) != 0 {
		t.Fatalf("stale failure still alerts: %+v", got)
	}
	// Disabled servers are skipped.
	disabled := []Server{{ID: "s1", Name: "whm", Status: "disabled"}}
	if got := failedAlertsFrom(cfg, disabled, map[string]*time.Time{}, failed, now); len(got) != 0 {
		t.Fatalf("disabled server alerts: %+v", got)
	}
}
