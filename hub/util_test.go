package main

import (
	"encoding/json"
	"testing"
)

func TestCanonicalJSON(t *testing.T) {
	// PostgreSQL jsonb pretty-prints with spaces; canonicalJSON must return the
	// exact compact form that the hub signs and the agent verifies.
	in := json.RawMessage("{\n  \"user\": \"alice\",\n  \"n\": 1\n}")
	got := string(canonicalJSON(in))
	want := `{"n":1,"user":"alice"}`
	if got != want {
		t.Fatalf("canonicalJSON = %s, want %s", got, want)
	}
	// Deterministic across different key orders.
	a := string(canonicalJSON([]byte(`{"b":2,"a":1}`)))
	b := string(canonicalJSON([]byte(`{"a":1,"b":2}`)))
	if a != b {
		t.Fatalf("not deterministic: %s vs %s", a, b)
	}
}

func TestTruthy(t *testing.T) {
	trues := []any{true, 1.0, int64(1), "1", "true", "yes", "on", "enabled", "active"}
	for _, v := range trues {
		if !truthy(v) {
			t.Errorf("truthy(%v) = false, want true", v)
		}
	}
	falses := []any{false, 0.0, int64(0), "0", "false", "no", "off", "disabled", ""}
	for _, v := range falses {
		if truthy(v) {
			t.Errorf("truthy(%v) = true, want false", v)
		}
	}
}

func TestJobNameOfSpec(t *testing.T) {
	if got := jobNameOfSpec(map[string]any{"job_name": "daily-full"}, "fallback"); got != "daily-full" {
		t.Fatalf("got %q", got)
	}
	if got := jobNameOfSpec(map[string]any{}, "fallback"); got != "fallback" {
		t.Fatalf("got %q", got)
	}
	if got := jobNameOfSpec(nil, "fallback"); got != "fallback" {
		t.Fatalf("got %q", got)
	}
}

func TestCommaList(t *testing.T) {
	got := commaList(" /a , /b,, /c ")
	if len(got) != 3 || got[0] != "/a" || got[2] != "/c" {
		t.Fatalf("got %v", got)
	}
}

func TestValidateTemplateSpec(t *testing.T) {
	ok := map[string]any{"job_name": "j", "backup_method": "compressed", "backup_type": "full"}
	if err := validateTemplateSpec(ok); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}
	bad := []map[string]any{
		{"backup_method": "compressed", "backup_type": "full"},
		{"job_name": "j", "backup_method": "teleport", "backup_type": "full"},
		{"job_name": "j", "backup_method": "compressed", "backup_type": "nonsense"},
		{"job_name": "j", "backup_method": "compressed", "backup_type": "full", "max_retries": 999.0},
	}
	for i, spec := range bad {
		if err := validateTemplateSpec(spec); err == nil {
			t.Errorf("bad spec %d accepted: %v", i, spec)
		}
	}
}
