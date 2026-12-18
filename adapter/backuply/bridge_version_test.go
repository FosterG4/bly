package backuply

import (
	"context"
	"strings"
	"testing"
)

func TestBridgeVersionAllowed(t *testing.T) {
	t.Setenv("BACKUPLY_BRIDGE_VERSIONS", "")
	if !bridgeVersionAllowed("1.3.8") {
		t.Fatal("1.3.8 should be allowlisted by default")
	}
	if bridgeVersionAllowed("1.4.0") {
		t.Fatal("1.4.0 should not be allowlisted by default")
	}
	t.Setenv("BACKUPLY_BRIDGE_VERSIONS", "1.3.8, 1.4.0")
	if !bridgeVersionAllowed("1.4.0") {
		t.Fatal("1.4.0 should be allowed by override")
	}
}

func TestBridgeDisabledOnUnknownVersion(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, append([]string{name}, args...))
		return "Backuply v1.4.0", "", nil
	}})
	_, err := r.openPanelBridge(context.Background())
	if err == nil || !strings.Contains(err.Error(), "panel bridge disabled") {
		t.Fatalf("err = %v, want panel bridge disabled", err)
	}
	if len(calls) != 1 || len(calls[0]) < 2 || calls[0][1] != "-v" {
		t.Fatalf("unexpected exec calls (bridge must fail before whmapi1): %v", calls)
	}
}

func TestBridgeAllowedOnTestedVersion(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, append([]string{name}, args...))
		if len(args) > 0 && args[0] == "-v" {
			return "Backuply v1.3.8", "", nil
		}
		return "", "stop after version check", context.DeadlineExceeded
	}})
	_, err := r.openPanelBridge(context.Background())
	if err == nil {
		t.Fatal("expected session creation to fail in fake")
	}
	if strings.Contains(err.Error(), "panel bridge disabled") {
		t.Fatalf("1.3.8 bridge should be allowed, got: %v", err)
	}
	if len(calls) < 2 || len(calls[1]) < 2 || calls[1][1] != "create_user_session" {
		t.Fatalf("whmapi1 was not attempted after version check: %v", calls)
	}
}
