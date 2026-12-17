package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gbackup/gbackup/proto"
)

func TestAdminAuth(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	if _, err := adminAuth("admin", "short", next); err == nil {
		t.Fatal("short password accepted")
	}
	h, err := adminAuth("admin", "correct-horse-battery", next)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		method, path, pass, fetchSite string
		want                          int
	}{
		{"GET", "/", "", "", 401},
		{"GET", "/metrics", "wrong", "", 401},
		{"GET", "/", "correct-horse-battery", "", 204},
		{"POST", "/clients", "correct-horse-battery", "same-origin", 204},
		{"POST", "/clients", "correct-horse-battery", "cross-site", 403},
		{"GET", "/healthz", "", "", 204},
		{"POST", "/agent/v1/sync", "", "", 204},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.pass != "" {
			r.SetBasicAuth("admin", c.pass)
		}
		if c.fetchSite != "" {
			r.Header.Set("Sec-Fetch-Site", c.fetchSite)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%+v: got %d", c, w.Code)
		}
	}
}

func TestSanitize(t *testing.T) {
	req := proto.SyncRequest{Report: proto.Report{
		Errors:   []proto.LogError{{Line: "a\x00b"}},
		Jobs:     []proto.ActualJob{{Name: "j\x00", Spec: map[string]any{"k\x00": []any{"v\x00"}}}},
		Restic:   &proto.ResticSummary{Message: "m\x00"},
		Warnings: []string{"w\xff"},
	}}
	sanitize(&req)
	r := req.Report
	if r.Errors[0].Line != "ab" || r.Jobs[0].Name != "j" || r.Restic.Message != "m" || r.Warnings[0] != "w�" {
		t.Fatalf("not sanitized: %+v", r)
	}
	if v, ok := r.Jobs[0].Spec["k"].([]any); !ok || v[0] != "v" {
		t.Fatalf("map not sanitized: %#v", r.Jobs[0].Spec)
	}
}

func TestHubCertCoversPublicURL(t *testing.T) {
	_, ca, key, err := generateCA()
	if err != nil {
		t.Fatal(err)
	}
	names, err := hubNames("https://hub.example.com:8443", "203.0.113.5")
	if err != nil {
		t.Fatal(err)
	}
	old, _, _ := generateServerCert(ca, key, []string{"localhost"})
	if certCovers(old, names) == nil {
		t.Fatal("localhost-only certificate reported as covering the public name")
	}
	fresh, _, err := generateServerCert(ca, key, names)
	if err != nil {
		t.Fatal(err)
	}
	if err := certCovers(fresh, names); err != nil {
		t.Fatal(err)
	}
	if _, err := hubNames("http://x", ""); err == nil {
		t.Fatal("http URL accepted")
	}
}
