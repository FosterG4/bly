package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// seenStore remembers executed command IDs across agent restarts so a hub (or
// an attacker replaying a captured sync response inside the 15-minute
// signature window) cannot run the same command twice. It is persisted 0600
// next to the agent config and pruned to the replay window.
type seenStore struct {
	mu   sync.Mutex
	path string
	ids  map[string]time.Time
}

const seenRetention = time.Hour // > 15 min signature window + clock skew

func loadSeenStore(path string) *seenStore {
	s := &seenStore{path: path, ids: map[string]time.Time{}}
	if raw, err := os.ReadFile(path); err == nil {
		var ids map[string]time.Time
		if json.Unmarshal(raw, &ids) == nil && ids != nil {
			s.ids = ids
		}
	}
	s.pruneLocked(time.Now().UTC())
	return s
}

// claim returns the commands not seen before (marked as seen and persisted
// before returning) and the repeated ones (rejected).
func (s *seenStore) claim(cmds []proto.SignedCommand) (fresh, repeated []proto.SignedCommand) {
	if s == nil {
		return cmds, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	s.pruneLocked(now)
	for _, c := range cmds {
		if _, ok := s.ids[c.ID]; ok {
			repeated = append(repeated, c)
			continue
		}
		s.ids[c.ID] = now
		fresh = append(fresh, c)
	}
	s.saveLocked()
	return fresh, repeated
}

func (s *seenStore) pruneLocked(now time.Time) {
	for id, at := range s.ids {
		if now.Sub(at) > seenRetention {
			delete(s.ids, id)
		}
	}
}

func (s *seenStore) saveLocked() {
	if s.path == "" {
		return
	}
	raw, err := json.Marshal(s.ids)
	if err != nil {
		return
	}
	dir := filepath.Dir(s.path)
	_ = os.MkdirAll(dir, 0o755)
	tmp, err := os.CreateTemp(dir, ".seen-*.tmp")
	if err != nil {
		return
	}
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(raw); err == nil {
		_ = tmp.Close()
		_ = os.Rename(tmp.Name(), s.path)
		return
	}
	_ = tmp.Close()
	_ = os.Remove(tmp.Name())
}
