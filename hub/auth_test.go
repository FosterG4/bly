package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSameOriginAllowed(t *testing.T) {
	h := &Hub{trustedOrigins: []string{"https://dash.example.test"}}
	r := httptest.NewRequest("POST", "https://hub.example.test/api/v1/clients", nil)
	r.Host = "hub.example.test"
	// Safe methods are always allowed.
	if !h.sameOriginAllowed(httptest.NewRequest("GET", "https://hub.example.test/x", nil)) {
		t.Fatal("GET refused")
	}
	// Trusted origin allowed even when the browser says cross-site.
	r.Header.Set("Origin", "https://dash.example.test")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if !h.sameOriginAllowed(r) {
		t.Fatal("trusted dashboard origin refused")
	}
	// Same origin by host allowed.
	r.Header.Set("Origin", "https://hub.example.test")
	if !h.sameOriginAllowed(r) {
		t.Fatal("same-origin host refused")
	}
	// Untrusted origin refused.
	r.Header.Set("Origin", "https://evil.example")
	if h.sameOriginAllowed(r) {
		t.Fatal("untrusted origin allowed")
	}
	// No Origin header and no Sec-Fetch-Site is treated as a non-browser client.
	r.Header.Del("Origin")
	r.Header.Del("Sec-Fetch-Site")
	if !h.sameOriginAllowed(r) {
		t.Fatal("non-browser write refused")
	}
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if h.sameOriginAllowed(r) {
		t.Fatal("cross-site write without Origin allowed")
	}
}

func TestLoginRateLimiterIPAndPrune(t *testing.T) {
	l := newLoginRateLimiter()
	now := time.Now()
	// Per-IP limit is shared across usernames.
	for i := 0; i < loginMaxFailedPerIP; i++ {
		if !l.allowed("ip:1.2.3.4", now) {
			t.Fatalf("IP blocked early at %d", i)
		}
		l.fail("ip:1.2.3.4", now)
	}
	if l.allowed("ip:1.2.3.4", now) {
		t.Fatal("IP not blocked after max failures")
	}
	// Per-username limit is separate.
	if !l.allowed("user:admin", now) {
		t.Fatal("username blocked by IP failures")
	}
	// Spraying many usernames leaves no permanent keys after the window.
	l2 := newLoginRateLimiter()
	l2.fail("user:a", now)
	l2.fail("user:b", now)
	l2.allowed("user:c", now.Add(loginWindow+time.Minute))
	if _, ok := l2.attempts["user:a"]; ok {
		t.Fatal("stale limiter key was not pruned")
	}
	if len(l2.attempts) != 0 {
		t.Fatalf("expected empty limiter map, got %d keys", len(l2.attempts))
	}
}

func TestVerifyPasswordOrDummy(t *testing.T) {
	hash, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !verifyPasswordOrDummy("correct horse battery staple", hash, true) {
		t.Fatal("valid password rejected")
	}
	if verifyPasswordOrDummy("wrong", hash, true) {
		t.Fatal("wrong password accepted")
	}
	// Unknown user: must fail without panicking and still perform argon2 work.
	if verifyPasswordOrDummy("correct horse battery staple", "", false) {
		t.Fatal("unknown user accepted")
	}
	if !strings.HasPrefix(dummyPasswordHash, "$argon2id$") {
		t.Fatalf("dummy hash has unexpected format: %q", dummyPasswordHash)
	}
}
