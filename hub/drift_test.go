package main

import (
	"strings"
	"testing"
)

func TestExpectedCron(t *testing.T) {
	cases := []struct {
		spec map[string]any
		want string
	}{
		{map[string]any{"schedule": "daily"}, "0 0 * * *"},
		{map[string]any{"schedule": "daily", "minute": "30", "hour": "2"}, "30 2 * * *"},
		{map[string]any{"schedule": "hourly"}, "0 * * * *"},
		{map[string]any{"schedule": "hourly", "minute": "15"}, "15 * * * *"},
		{map[string]any{"schedule": "weekly"}, "0 0 * * 0"},
		{map[string]any{"schedule": "weekly", "weekday": "3", "hour": "4"}, "0 4 * * 3"},
		{map[string]any{"schedule": "monthly"}, "0 0 1 * *"},
		{map[string]any{"schedule": "custom", "cron": "5  4 * * 1"}, "5 4 * * 1"},
		{map[string]any{"cron": "1 2 3 4 5"}, "1 2 3 4 5"},
		{map[string]any{"schedule": "custom", "cron": "bad"}, ""},
		{map[string]any{}, "0 0 * * *"},
	}
	for _, c := range cases {
		if got := expectedCron(c.spec); got != c.want {
			t.Errorf("expectedCron(%v) = %q, want %q", c.spec, got, c.want)
		}
	}
}

// TestExpectedCronMatchesAdapterDefaults ensures drift's derived cron equals
// what adapter/backuply toArgs produces for the same spec, including blanks.
func TestExpectedCronMatchesAdapterDefaults(t *testing.T) {
	// These must mirror adapter/backuply jobSpec.toArgs defaults.
	cases := []struct {
		name string
		spec map[string]any
		want string
	}{
		{"daily", map[string]any{"schedule": "daily", "minute": "5", "hour": "6"}, "5 6 * * *"},
		{"daily blanks", map[string]any{"schedule": "daily", "minute": "", "hour": ""}, "0 0 * * *"},
		{"weekly", map[string]any{"schedule": "weekly", "minute": "1", "hour": "2", "weekday": "3"}, "1 2 * * 3"},
		{"weekly defaults", map[string]any{"schedule": "weekly"}, "0 0 * * 0"},
		{"monthly", map[string]any{"schedule": "monthly", "minute": "7", "hour": "8", "day": "15"}, "7 8 15 * *"},
		{"monthly defaults", map[string]any{"schedule": "monthly"}, "0 0 1 * *"},
		{"hourly", map[string]any{"schedule": "hourly", "minute": "20"}, "20 * * * *"},
		{"hourly default", map[string]any{"schedule": "hourly"}, "0 * * * *"},
		{"custom", map[string]any{"schedule": "custom", "cron": "0 3 * * 1"}, "0 3 * * 1"},
		{"blank schedule", map[string]any{}, "0 0 * * *"},
		{"blank with cron", map[string]any{"cron": "0 0 1 1 *"}, "0 0 1 1 *"},
	}
	for _, c := range cases {
		if got := expectedCron(c.spec); got != c.want {
			t.Errorf("%s: expectedCron(%v) = %q, want %q", c.name, c.spec, got, c.want)
		}
	}
}

func TestJobSpecDiffsSchedule(t *testing.T) {
	desired := map[string]any{"schedule": "daily", "minute": "30", "hour": "2"}
	same := map[string]any{"cron": "30 2 * * *"}
	if d := jobSpecDiffs(desired, same); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
	other := map[string]any{"cron": "0 0 * * *"}
	d := jobSpecDiffs(desired, other)
	if len(d) != 1 || !strings.Contains(d[0], "schedule") || !strings.Contains(d[0], "30 2 * * *") {
		t.Fatalf("unexpected diff: %v", d)
	}
	// custom cron
	custom := map[string]any{"schedule": "custom", "cron": "15 3 * * *"}
	if d := jobSpecDiffs(custom, map[string]any{"cron": "15 3 * * *"}); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
	if d := jobSpecDiffs(custom, map[string]any{"cron": "0 3 * * *"}); len(d) != 1 {
		t.Fatalf("expected schedule diff, got %v", d)
	}
	// Live Backuply stores UI-created schedules zero-padded ("00 00 * * 0"):
	// that must equal the template's derived "0 0 * * 0".
	weekly := map[string]any{"schedule": "weekly", "minute": "0", "hour": "0", "weekday": "0"}
	if d := jobSpecDiffs(weekly, map[string]any{"cron": "00 00 * * 0"}); len(d) != 0 {
		t.Fatalf("zero-padded cron should match: %v", d)
	}
	if d := jobSpecDiffs(
		map[string]any{"schedule": "daily", "minute": "30", "hour": "3"},
		map[string]any{"cron": "00 00 * * 0"},
	); len(d) != 1 || !strings.Contains(d[0], "schedule") {
		t.Fatalf("expected schedule diff for daily 03:30 vs weekly 00:00, got %v", d)
	}
}

func TestJobSpecDiffsExcludePaths(t *testing.T) {
	desired := map[string]any{"exclude_paths": []any{"/tmp", "/var/tmp/"}}
	if d := jobSpecDiffs(desired, map[string]any{"exclude_files": "/var/tmp,/tmp"}); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
	d := jobSpecDiffs(desired, map[string]any{"exclude_files": "/tmp"})
	if len(d) != 1 || !strings.Contains(d[0], "exclude_paths") {
		t.Fatalf("unexpected diff: %v", d)
	}
	// desired empty, actual has paths -> diff
	d = jobSpecDiffs(map[string]any{"exclude_paths": ""}, map[string]any{"exclude_files": "/tmp"})
	if len(d) != 1 {
		t.Fatalf("expected diff, got %v", d)
	}
	// both empty -> equal
	if d := jobSpecDiffs(map[string]any{"exclude_paths": []string{}}, map[string]any{"exclude_files": ""}); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
}

func TestJobSpecDiffsMaxRetries(t *testing.T) {
	desired := map[string]any{"max_retries": float64(3)}
	if d := jobSpecDiffs(desired, map[string]any{"retry_limit": float64(3)}); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
	d := jobSpecDiffs(desired, map[string]any{"retry_limit": float64(0)})
	if len(d) != 1 || !strings.Contains(d[0], "max_retries") {
		t.Fatalf("unexpected diff: %v", d)
	}
	// actual missing retry_limit behaves as 0
	d = jobSpecDiffs(desired, map[string]any{})
	if len(d) != 1 {
		t.Fatalf("unexpected diff: %v", d)
	}
	if d := jobSpecDiffs(map[string]any{"max_retries": float64(0)}, map[string]any{}); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
}

func TestJobSpecDiffsExistingFields(t *testing.T) {
	desired := map[string]any{
		"backup_method": "compressed",
		"backup_type":   "full",
		"backup_server": "-1",
		"backup_path":   "/backup",
	}
	actual := map[string]any{
		"backup_method":     "compressed",
		"type":              "full",
		"backup_server":     "-1",
		"local_backup_path": "/backup/",
	}
	if d := jobSpecDiffs(desired, actual); len(d) != 0 {
		t.Fatalf("unexpected diff: %v", d)
	}
	actual["type"] = "home"
	if d := jobSpecDiffs(desired, actual); len(d) != 1 {
		t.Fatalf("expected type diff, got %v", d)
	}
}
