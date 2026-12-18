package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestSeenStorePersistsAndRejectsReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.json.seen.json")
	s := loadSeenStore(path)
	cmd := proto.SignedCommand{ID: "cmd-1", Type: proto.CmdBackupNow}
	fresh, dup := s.claim([]proto.SignedCommand{cmd})
	if len(fresh) != 1 || len(dup) != 0 {
		t.Fatalf("first claim: fresh=%d dup=%d", len(fresh), len(dup))
	}
	// Simulate agent restart: a new store reads the persisted IDs.
	s2 := loadSeenStore(path)
	fresh2, dup2 := s2.claim([]proto.SignedCommand{cmd})
	if len(fresh2) != 0 || len(dup2) != 1 || dup2[0].ID != "cmd-1" {
		t.Fatalf("replay not rejected after reload: fresh=%d dup=%d", len(fresh2), len(dup2))
	}
	// File is 0600.
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("seen file: %v", err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("seen file mode = %o, want 600", st.Mode().Perm())
	}
	// Old entries are pruned outside the replay window.
	s2.ids["old"] = time.Now().UTC().Add(-2 * seenRetention)
	fresh3, dup3 := s2.claim([]proto.SignedCommand{{ID: "cmd-2", Type: proto.CmdBackupNow}})
	if len(fresh3) != 1 || len(dup3) != 0 {
		t.Fatalf("new command after prune: fresh=%d dup=%d", len(fresh3), len(dup3))
	}
	if _, still := s2.ids["old"]; still {
		t.Fatal("old seen id was not pruned")
	}
}
