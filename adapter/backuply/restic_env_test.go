package backuply

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestResticPasswordOnlyPassedToRestic(t *testing.T) {
	t.Setenv("RESTIC_PASSWORD", "")
	_ = os.Unsetenv("RESTIC_PASSWORD")
	var gotName string
	var gotEnv []string
	var gotArgs []string
	var cliCalls []string
	r := NewReal(Options{
		ResticRepo:     "/repo",
		ResticPassword: "s3cret-restic",
		ExecWithEnv: func(ctx context.Context, name string, env []string, args ...string) (string, string, error) {
			gotName = name
			gotEnv = env
			gotArgs = args
			return `[]`, "", nil
		},
		Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
			cliCalls = append(cliCalls, name)
			return "ok", "", nil
		},
	})
	if _, err := r.resticSummary(context.Background()); err != nil {
		t.Fatalf("resticSummary: %v", err)
	}
	if os.Getenv("RESTIC_PASSWORD") != "" {
		t.Fatal("RESTIC_PASSWORD was set on the agent process environment")
	}
	if gotName != "restic" || len(gotArgs) < 3 || gotArgs[0] != "-r" || gotArgs[1] != "/repo" {
		t.Fatalf("unexpected restic invocation: name=%q args=%v", gotName, gotArgs)
	}
	found := false
	for _, kv := range gotEnv {
		if kv == "RESTIC_PASSWORD=s3cret-restic" {
			found = true
		}
		if strings.HasPrefix(kv, "RESTIC_PASSWORD=") && kv != "RESTIC_PASSWORD=s3cret-restic" {
			t.Fatalf("unexpected RESTIC_PASSWORD entry: %q", kv)
		}
	}
	if !found {
		t.Fatalf("RESTIC_PASSWORD missing from restic env: %v", gotEnv)
	}
	// Ordinary Backuply CLI exec calls never receive restic's env function.
	if len(cliCalls) != 0 {
		t.Fatalf("unexpected plain Exec calls: %v", cliCalls)
	}
}

func TestResticNoPasswordLeavesEnvEmpty(t *testing.T) {
	_ = os.Unsetenv("RESTIC_PASSWORD")
	var gotEnv []string
	r := NewReal(Options{
		ResticRepo: "/repo",
		ExecWithEnv: func(ctx context.Context, name string, env []string, args ...string) (string, string, error) {
			gotEnv = env
			return `[]`, "", nil
		},
	})
	if _, err := r.resticSummary(context.Background()); err != nil {
		t.Fatalf("resticSummary: %v", err)
	}
	if len(gotEnv) != 0 {
		t.Fatalf("expected no extra env without password, got %v", gotEnv)
	}
	if os.Getenv("RESTIC_PASSWORD") != "" {
		t.Fatal("RESTIC_PASSWORD leaked into agent env")
	}
}
