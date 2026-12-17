package backuply

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestApplyJobFailsWhenListFails(t *testing.T) {
	calls := 0
	r := NewReal(Options{Exec: func(context.Context, string, ...string) (string, string, error) {
		calls++
		return "", "boom", errors.New("exit 1")
	}})
	if _, err := r.ApplyJob(context.Background(), map[string]any{"job_name": "x"}); err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestParseLogErrorsKeepsNewest(t *testing.T) {
	got := ParseLogErrors("l", "error one\nerror two\nerror three", 2)
	if len(got) != 2 || !strings.Contains(got[1].Line, "three") {
		t.Fatalf("got %+v", got)
	}
}

func TestResticFailureStillReported(t *testing.T) {
	r := NewReal(Options{ResticRepo: "/r", LogDir: t.TempDir(), Exec: func(context.Context, string, ...string) (string, string, error) {
		return "", "no repo", errors.New("exit 1")
	}})
	rep, err := r.CollectState(context.Background())
	if err != nil || rep.Restic == nil || rep.Restic.Ok {
		t.Fatalf("restic=%+v err=%v", rep.Restic, err)
	}
}
