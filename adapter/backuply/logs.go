package backuply

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// logNameRe is the allowlist for files read from the Backuply log directory:
// a plain name ending in .log, no path separators or traversal.
var logNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}\.log$`)

const (
	maxLogFiles     = 10
	maxLogTailBytes = 16 << 10 // last 16 KiB of each file
	maxLogTailLines = 200
)

// ReadLogFileSafe reads the tail of one Backuply log file from dir. Only
// regular files with an allowlisted *.log name directly inside dir are read;
// symlinks are refused (Lstat + IsRegular) so a log name cannot point outside
// the log directory. Control characters are stripped, newlines kept.
func ReadLogFileSafe(dir, name string) (tail string, size int64, modified string, truncated bool, ok bool) {
	if !logNameRe.MatchString(name) || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return "", 0, "", false, false
	}
	full := filepath.Join(dir, name)
	st, err := os.Lstat(full)
	if err != nil || !st.Mode().IsRegular() {
		return "", 0, "", false, false
	}
	f, err := os.Open(full)
	if err != nil {
		return "", 0, "", false, false
	}
	defer f.Close()
	size = st.Size()
	if size > maxLogTailBytes {
		truncated = true
		if _, err := f.Seek(-maxLogTailBytes, io.SeekEnd); err != nil {
			return "", 0, "", false, false
		}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLogTailBytes))
	if err != nil {
		return "", 0, "", false, false
	}
	s := strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		}
		return r
	}, string(data))
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if truncated && len(lines) > 1 {
		// We seeked into the middle of a line: drop the leading fragment.
		lines = lines[1:]
	}
	if len(lines) > maxLogTailLines {
		lines = lines[len(lines)-maxLogTailLines:]
		truncated = true
	}
	return strings.Join(lines, "\n"), size, st.ModTime().UTC().Format(time.RFC3339), truncated, true
}

// collectLogs reads the tails of the Backuply log files in the log directory.
func (r *Real) collectLogs(_ context.Context) ([]proto.LogFile, error) {
	dir := r.opts.LogDir
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type cand struct {
		name string
		mod  time.Time
	}
	var cands []cand
	for _, e := range entries {
		name := e.Name()
		if !logNameRe.MatchString(name) || e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() {
			continue
		}
		cands = append(cands, cand{name: name, mod: st.ModTime()})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	out := make([]proto.LogFile, 0, len(cands))
	for _, c := range cands {
		if len(out) >= maxLogFiles {
			break
		}
		tail, size, modified, truncated, ok := ReadLogFileSafe(dir, c.name)
		if !ok {
			continue
		}
		out = append(out, proto.LogFile{Name: c.name, Size: size, Modified: modified, Tail: tail, Truncated: truncated})
	}
	return out, nil
}
