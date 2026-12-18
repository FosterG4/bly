package main

import (
	"testing"
	"time"
)

func TestFastPollWindow(t *testing.T) {
	h := &Hub{pollSec: 60, fastPoll: map[string]time.Time{}}
	if got := h.nextPollSeconds("s1"); got != 60 {
		t.Fatalf("default poll = %d, want 60", got)
	}
	h.markFastPoll("s1")
	if got := h.nextPollSeconds("s1"); got != 3 {
		t.Fatalf("fast poll = %d, want 3", got)
	}
	// Another server is unaffected.
	if got := h.nextPollSeconds("s2"); got != 60 {
		t.Fatalf("other server poll = %d, want 60", got)
	}
	// Expired window falls back to the default.
	h.fastPoll["s1"] = time.Now().UTC().Add(-time.Second)
	if got := h.nextPollSeconds("s1"); got != 60 {
		t.Fatalf("expired fast poll = %d, want 60", got)
	}
}

func TestParseProbePort(t *testing.T) {
	cases := map[string]int{"": 22, "22": 22, "2222": 2222, "0": 0, "bad": 22, "70000": 22, "-1": 22}
	for in, want := range cases {
		if got := parseProbePort(in); got != want {
			t.Errorf("parseProbePort(%q) = %d, want %d", in, got, want)
		}
	}
}
