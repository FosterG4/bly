package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := hashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("unexpected hash format: %q", hash)
	}
	if strings.Contains(hash, "correct horse") {
		t.Fatal("hash contains plaintext")
	}
	if !verifyPassword("correct horse battery staple", hash) {
		t.Fatal("correct password rejected")
	}
	if verifyPassword("wrong password", hash) {
		t.Fatal("wrong password accepted")
	}
	if verifyPassword("x", "not-a-hash") {
		t.Fatal("malformed hash accepted")
	}
	// Different salts produce different hashes.
	hash2, _ := hashPassword("correct horse battery staple")
	if hash == hash2 {
		t.Fatal("same hash for two passwords")
	}
}

func TestRoles(t *testing.T) {
	if roleCanAdmin("viewer") || roleCanAdmin("operator") || !roleCanAdmin("admin") {
		t.Fatal("admin role check wrong")
	}
	if roleCanWrite("viewer") || !roleCanWrite("operator") || !roleCanWrite("admin") {
		t.Fatal("write role check wrong")
	}
	if !validRole("viewer") || !validRole("operator") || !validRole("admin") || validRole("root") {
		t.Fatal("role validation wrong")
	}
	for _, cmd := range []string{"backup_now", "restore_check", "collect_state"} {
		if !operatorAllowedCommands[cmd] {
			t.Errorf("operator should be allowed %q", cmd)
		}
	}
	for _, cmd := range []string{"update", "apply_template", "delete_job", "settings_update", "enable_job", "restore"} {
		if operatorAllowedCommands[cmd] {
			t.Errorf("operator must not be allowed %q", cmd)
		}
	}
	if !proto.IsDestructiveCommandType(proto.CmdRestore) {
		t.Error("restore must require a second confirmation (destructive)")
	}
	if !proto.IsDestructiveCommandType(proto.CmdDeleteJob) || proto.IsDestructiveCommandType(proto.CmdBackupNow) {
		t.Error("destructive classification wrong")
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := cursor{T: time.Now().UTC().Truncate(time.Microsecond), ID: "8f14e45f-ceea-467a-9e8b-0e1a2b3c4d5e"}
	got, err := decodeCursor(encodeCursor(c))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.ID != c.ID || !got.T.Equal(c.T) {
		t.Fatalf("cursor changed: %+v -> %+v", c, got)
	}
	if _, err := decodeCursor("not-base64!!"); err == nil {
		t.Fatal("invalid cursor accepted")
	}
	if _, err := decodeCursor("e30"); err == nil { // "{}"
		t.Fatal("cursor without id accepted")
	}
}

func TestParseAPILimit(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/runs", nil)
	if n, err := parseAPILimit(r, 100); err != nil || n != 100 {
		t.Fatalf("default limit: %d %v", n, err)
	}
	for _, v := range []string{"0", "201", "-1", "abc"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/runs?limit="+v, nil)
		if _, err := parseAPILimit(r, 100); err == nil {
			t.Errorf("limit %q accepted", v)
		}
	}
	r = httptest.NewRequest(http.MethodGet, "/api/v1/runs?limit=200", nil)
	if n, err := parseAPILimit(r, 100); err != nil || n != 200 {
		t.Fatalf("max limit: %d %v", n, err)
	}
}

func TestParseTrustedProxies(t *testing.T) {
	nets := parseTrustedProxies("10.0.0.1, 192.168.1.0/24, bad")
	if len(nets) != 2 {
		t.Fatalf("expected 2 nets, got %d", len(nets))
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:1234"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	h := &Hub{trustedNets: nets}
	if got := h.clientIP(r); got != "203.0.113.9" {
		t.Fatalf("trusted proxy XFF not used: %q", got)
	}
	r.RemoteAddr = "203.0.113.50:1234"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := h.clientIP(r); got != "203.0.113.50" {
		t.Fatalf("untrusted proxy XFF was trusted: %q", got)
	}
}

func TestLoginRateLimiter(t *testing.T) {
	l := newLoginRateLimiter()
	now := time.Now()
	for i := 0; i < loginMaxFailed; i++ {
		if !l.allowed("k", now) {
			t.Fatalf("blocked early at %d", i)
		}
		l.fail("k", now)
	}
	if l.allowed("k", now) {
		t.Fatal("not blocked after max failures")
	}
	if !l.allowed("other", now) {
		t.Fatal("different key blocked")
	}
	if !l.allowed("k", now.Add(loginWindow+time.Second)) {
		t.Fatal("still blocked after window")
	}
	l.fail("k", now)
	l.reset("k")
	if !l.allowed("k", now) {
		t.Fatal("reset did not clear")
	}
}

func TestWithAPIIDReturnsJSON404(t *testing.T) {
	called := false
	h := withAPIID(func(w http.ResponseWriter, r *http.Request) { called = true })
	r := httptest.NewRequest(http.MethodGet, "/api/v1/servers/nope", nil)
	r.SetPathValue("id", "nope")
	w := httptest.NewRecorder()
	h(w, r)
	if called {
		t.Fatal("handler called for malformed id")
	}
	if w.Code != 404 {
		t.Fatalf("status = %d", w.Code)
	}
	var body struct {
		Error apiError `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v (%s)", err, w.Body.String())
	}
	if body.Error.Code != "not_found" || body.Error.Message == "" {
		t.Fatalf("unexpected error envelope: %+v", body.Error)
	}
}
