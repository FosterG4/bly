package main

import (
	"strings"
	"testing"
)

func TestSanitizeJobSpecNormalizes(t *testing.T) {
	clean, err := sanitizeJobSpec(map[string]any{
		"job_name": "  Nightly full  ", "backup_method": "compressed", "backup_type": "full",
		"backup_server": "-1", "backup_path": "/backup", "schedule": "weekly",
		"minute": "15", "hour": "3", "weekday": "0", "users": "all",
		"max_retries": float64(3), "rotation_limit": float64(2), "enabled": true,
		"exclude_paths": "/public_html/cache,/public_html/wp-content/cache",
	})
	if err != nil {
		t.Fatalf("sanitizeJobSpec: %v", err)
	}
	if clean["job_name"] != "Nightly full" || clean["schedule"] != "weekly" || clean["hour"] != "3" {
		t.Fatalf("unexpected clean: %#v", clean)
	}
	if clean["day"] != "*" || clean["month"] != "*" || clean["cron"] != nil {
		t.Fatalf("defaults wrong: %#v", clean)
	}
	if clean["max_retries"] != 3 || clean["rotation_limit"] != 2 || clean["enabled"] != true {
		t.Fatalf("numbers/bool wrong: %#v", clean)
	}

	// Minimal spec gets defaults.
	min, err := sanitizeJobSpec(map[string]any{"job_name": "j1"})
	if err != nil {
		t.Fatalf("minimal: %v", err)
	}
	for k, want := range map[string]any{"backup_method": "compressed", "backup_type": "full", "backup_server": "-1", "backup_path": "/backup", "schedule": "daily", "users": "all", "enabled": true} {
		if min[k] != want {
			t.Errorf("minimal %s = %v want %v", k, min[k], want)
		}
	}

	// Custom cron wins and is normalized.
	c, err := sanitizeJobSpec(map[string]any{"job_name": "c1", "cron": " 30 2  * * 0 ", "schedule": "weekly"})
	if err != nil {
		t.Fatalf("cron: %v", err)
	}
	if c["schedule"] != "custom" || c["cron"] != "30 2 * * 0" {
		t.Fatalf("cron clean = %#v", c)
	}
}

func TestSanitizeJobSpecRejectsBadInput(t *testing.T) {
	cases := map[string]map[string]any{
		"empty":            {},
		"missing name":     {"backup_type": "full"},
		"name dash":        {"job_name": "-rf"},
		"name semicolon":   {"job_name": "a;rm -rf /"},
		"name too long":    {"job_name": strings.Repeat("a", 200)},
		"unknown field":    {"job_name": "j", "shell": "id"},
		"bad method":       {"job_name": "j", "backup_method": "zip"},
		"bad type":         {"job_name": "j", "backup_type": "everything"},
		"bad server":       {"job_name": "j", "backup_server": "1;id"},
		"bad path":         {"job_name": "j", "backup_path": "relative"},
		"traversal path":   {"job_name": "j", "backup_path": "/backup/../etc"},
		"bad schedule":     {"job_name": "j", "schedule": "sometimes"},
		"custom no cron":   {"job_name": "j", "schedule": "custom"},
		"cron 4 fields":    {"job_name": "j", "cron": "0 0 * *"},
		"cron metachar":    {"job_name": "j", "cron": "0 0 * * *;id"},
		"bad hour":         {"job_name": "j", "schedule": "daily", "hour": "2;id"},
		"bad users":        {"job_name": "j", "users": "alice;bob"},
		"bad retries":      {"job_name": "j", "max_retries": float64(1000)},
		"fraction retries": {"job_name": "j", "max_retries": 1.5},
		"bad enabled":      {"job_name": "j", "enabled": "yes"},
		"bad filter":       {"job_name": "j", "account_filter": "id;rm"},
	}
	for name, spec := range cases {
		if _, err := sanitizeJobSpec(spec); err == nil {
			t.Errorf("%s: expected rejection for %#v", name, spec)
		}
	}
}
