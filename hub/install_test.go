package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenderInstallScript(t *testing.T) {
	ca := "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----"
	script := renderInstallScript("https://hub.example.com:8443", "https://dash.example.com", ca)
	for _, want := range []string{
		`HUB_URL="https://hub.example.com:8443"`,
		`BASE_URL="https://dash.example.com"`,
		ca,
		"--token=*)",
		"--uninstall",
		"/install/agent",
		"/install/agent.sha256",
		"checksum mismatch",
		"systemctl enable gbackup-agent",
		"GBackup agent installed and running",
		"/usr/local/bin/gbackup-agent-uninstall",
		"sudo gbackup-agent-uninstall",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("rendered script missing %q", want)
		}
	}
	for _, leftover := range []string{"@@HUB_URL@@", "@@BASE_URL@@", "@@CA_PEM@@"} {
		if strings.Contains(script, leftover) {
			t.Errorf("placeholder %s left in rendered script", leftover)
		}
	}
}

func TestInstallBaseFallsBackToHubURL(t *testing.T) {
	h := &Hub{hubURL: "https://hub.example.com:8443/"}
	if got := h.installBase(); got != "https://hub.example.com:8443" {
		t.Fatalf("installBase = %q", got)
	}
	h.installBaseURL = "https://dash.example.com/"
	if got := h.installBase(); got != "https://dash.example.com" {
		t.Fatalf("installBase override = %q", got)
	}
}

func TestNormalizeServerTags(t *testing.T) {
	got := normalizeServerTags([]string{" Prod ", "prod", "", "EU\n", "eu"})
	if len(got) != 2 || got[0] != "prod" || got[1] != "eu" {
		t.Fatalf("tags = %v", got)
	}
}

func TestInstallAgentChecksumHandler(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "agent")
	payload := []byte("fake-agent-binary")
	if err := os.WriteFile(p, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	h := &Hub{agentBinaryPath: p}
	rec := httptest.NewRecorder()
	h.handleInstallAgentChecksum(rec, httptest.NewRequest(http.MethodGet, "/install/agent.sha256", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	sum := sha256.Sum256(payload)
	want := hex.EncodeToString(sum[:]) + "  gbackup-agent\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q", cc)
	}

	// Unconfigured hub -> 404 (never a fake checksum).
	rec2 := httptest.NewRecorder()
	(&Hub{}).handleInstallAgentChecksum(rec2, httptest.NewRequest(http.MethodGet, "/install/agent.sha256", nil))
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("unconfigured status = %d", rec2.Code)
	}
}
