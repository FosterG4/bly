package main

import (
	"testing"
	"time"
)

func TestPruneRestartWindowAndAlertKey(t *testing.T) {
	now := time.Now().UTC()
	ev := []time.Time{now.Add(-15 * time.Minute), now.Add(-9 * time.Minute), now.Add(-4 * time.Minute), now.Add(-time.Minute)}
	got := pruneRestartWindow(ev, now)
	if len(got) != 3 {
		t.Fatalf("window = %v", got)
	}
	// Flapping: 3 events within 10 minutes stay; threshold reachable.
	got3 := pruneRestartWindow(append(got, now), now)
	if len(got3) != 4 {
		t.Fatalf("window = %v", got3)
	}
	// Monitoring threshold alert keys are stable over sliding Since values.
	a1 := Alert{Kind: "monitor_cpu", ServerID: "s1", Since: "2026-01-01T00:00:00Z"}
	a2 := Alert{Kind: "monitor_cpu", ServerID: "s1", Since: "2026-01-01T00:10:00Z"}
	if alertKey(a1) != alertKey(a2) {
		t.Fatalf("monitor keys must be stable: %q vs %q", alertKey(a1), alertKey(a2))
	}
	if alertKey(Alert{Kind: "monitor_cpu", ServerID: "s2"}) == alertKey(a1) {
		t.Fatal("different servers must have different keys")
	}
	// Incident alerts keep Since (one per incident).
	i1 := Alert{Kind: "incident:service_down:httpd", ServerID: "s1", Since: "2026-01-01T00:00:00Z"}
	i2 := Alert{Kind: "incident:service_down:httpd", ServerID: "s1", Since: "2026-01-01T01:00:00Z"}
	if alertKey(i1) == alertKey(i2) {
		t.Fatal("incident keys must include Since")
	}
}
