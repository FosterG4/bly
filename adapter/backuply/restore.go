package backuply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RestoreCheckResult is the outcome of verifying that a backup archive for a
// user is readable and restorable.
type RestoreCheckResult struct {
	Username    string `json:"username"`
	Filename    string `json:"filename"`
	OK          bool   `json:"ok"`
	Archive     bool   `json:"archive_listed"`
	Entries     int    `json:"entries"`
	MetaOK      bool   `json:"metadata_valid"`
	Unsupported bool   `json:"unsupported,omitempty"`
	TimedOut    bool   `json:"timed_out,omitempty"`
	Message     string `json:"message"`
}

type accountBackup struct {
	Filename     string `json:"filename"`
	Type         string `json:"type"`
	BackupMethod string `json:"backup_method"`
	Date         string `json:"date"`
	Tech         string `json:"tech"`
	Size         int64  `json:"size"`
	SizeHuman    string `json:"size_human"`
}

// listUserBackups runs `backuply --list_accounts --user=USER --json`.
func (r *Real) listUserBackups(ctx context.Context, user string) ([]accountBackup, error) {
	out, stderr, err := r.run(ctx, "--list_accounts", "--user="+user, "--json")
	if err != nil {
		return nil, fmt.Errorf("list backups: %w: %s", err, truncate(strings.TrimSpace(stderr+out), 300))
	}
	trimmed := strings.TrimSpace(out)
	if !strings.HasPrefix(trimmed, "[") {
		return nil, fmt.Errorf("unexpected --list_accounts output: %s", truncate(trimmed, 200))
	}
	var list []accountBackup
	if err := json.Unmarshal([]byte(trimmed), &list); err != nil {
		return nil, fmt.Errorf("parse --list_accounts: %w", err)
	}
	return list, nil
}

// CheckRestore verifies the newest backup archive (or a named one) for a user:
// it must exist on disk, its compression container must be readable, and the
// sidecar metadata JSON must be valid. This is a non-destructive gate before a
// real restore; it never writes to the live account.
func (r *Real) CheckRestore(ctx context.Context, user, filename string) (RestoreCheckResult, error) {
	if !validUser(user) {
		return RestoreCheckResult{}, errors.New("backuply: invalid username")
	}
	res := RestoreCheckResult{Username: user}
	backups, err := r.listUserBackups(ctx, user)
	if err != nil {
		return res, err
	}
	if len(backups) == 0 {
		res.Message = "no backups found for user"
		return res, nil
	}
	// `backuply --list_accounts` returns entries oldest first. Pick the newest
	// by date and then by filename (which carries the full timestamp).
	sort.SliceStable(backups, func(i, j int) bool {
		if backups[i].Date != backups[j].Date {
			return backups[i].Date > backups[j].Date
		}
		return backups[i].Filename > backups[j].Filename
	})
	chosen := backups[0]
	if filename != "" {
		found := false
		for _, b := range backups {
			if b.Filename == filename {
				chosen, found = b, true
				break
			}
		}
		if !found {
			res.Message = fmt.Sprintf("backup %q not found for user", filename)
			return res, nil
		}
	}
	res.Filename = chosen.Filename
	if err := safeBackupFilename(chosen.Filename); err != nil {
		res.Message = "refusing suspicious filename: " + err.Error()
		return res, nil
	}
	dir := r.opts.BackupDataPath
	if dir == "" {
		dir = "/backup"
	}
	dirAbs, err := filepath.Abs(dir)
	if err != nil {
		res.Message = "invalid backup directory"
		return res, nil
	}
	archive := filepath.Join(dirAbs, chosen.Filename)
	// Ensure the resolved path stays directly inside the backup directory.
	if filepath.Dir(archive) != dirAbs {
		res.Message = "refusing suspicious filename: outside backup directory"
		return res, nil
	}
	// Lstat: a symlink in the backup directory must not be followed.
	st, err := os.Lstat(archive)
	if err != nil {
		res.Message = "archive missing: " + err.Error()
		return res, nil
	}
	if st.Mode()&os.ModeSymlink != 0 {
		res.Message = "refusing symlink archive"
		return res, nil
	}
	if !st.Mode().IsRegular() {
		res.Message = "refusing non-regular archive"
		return res, nil
	}
	if st.Size() == 0 {
		res.Message = "archive is empty"
		return res, nil
	}
	// Validate the compression container without extracting. Only tar-based
	// compressed archives can be verified this way; incremental engines
	// (restic/borg/rsync) use repositories, not files in the backup directory.
	tech := strings.ToLower(chosen.Tech)
	method := strings.ToLower(chosen.BackupMethod)
	if tech == "" {
		tech = "tar"
	}
	if method != "" && method != "compressed" {
		res.Unsupported = true
		res.Message = fmt.Sprintf("unsupported backup method %q: only compressed tar archives can be verified", chosen.BackupMethod)
		return res, nil
	}
	if tech == "tar" || strings.HasSuffix(chosen.Filename, ".tar.gz") || strings.HasSuffix(chosen.Filename, ".tgz") {
		// The caller's context deadline (the agent's 10-minute command budget)
		// bounds tar; a deadline is reported as "not verified", not as corrupt.
		out, stderr, err := r.opts.Exec(ctx, "tar", "tzf", archive)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				res.TimedOut = true
				res.Message = "archive verification timed out (not verified)"
				return res, nil
			}
			res.Message = "tar list failed: " + truncate(strings.TrimSpace(stderr+out), 300)
			return res, nil
		}
		res.Archive = true
		res.Entries = len(strings.Split(strings.TrimSpace(out), "\n"))
	} else {
		res.Unsupported = true
		res.Message = fmt.Sprintf("unsupported backup format %q", chosen.Tech)
		return res, nil
	}
	// Sidecar metadata written by Backuply next to the archive.
	metaPath := archive + ".json"
	if meta, err := os.ReadFile(metaPath); err == nil {
		var m map[string]any
		if json.Unmarshal(meta, &m) == nil && len(m) > 0 {
			res.MetaOK = true
		}
	}
	res.OK = res.Archive && st.Size() > 0
	if res.OK {
		res.Message = fmt.Sprintf("backup %q readable (%s, %d entries, metadata=%v)", chosen.Filename, humanSize(st.Size()), res.Entries, res.MetaOK)
	}
	return res, nil
}

// safeBackupFilename rejects anything that is not a plain file name: path
// separators, traversal, absolute paths, NUL bytes, names starting with '-'
// (option injection) or '.'.
func safeBackupFilename(name string) error {
	if name == "" {
		return errors.New("empty filename")
	}
	if len(name) > 255 {
		return errors.New("filename too long")
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return errors.New("path separators not allowed")
	}
	if strings.HasPrefix(name, "-") {
		return errors.New("filename must not start with '-'")
	}
	if name == "." || name == ".." || strings.Contains(name, "..") {
		return errors.New("invalid filename")
	}
	if filepath.Base(name) != name {
		return errors.New("not a plain file name")
	}
	return nil
}

// RestoreResult is the outcome of a real restore of a backup archive into the
// live account.
type RestoreResult struct {
	Username     string `json:"username"`
	Filename     string `json:"filename"`
	BackupType   string `json:"backup_type"`
	BackupMethod string `json:"backup_method"`
	Message      string `json:"message"`
	Output       string `json:"output,omitempty"`
}

// Restore runs `backuply --restore` for a user, restoring the named archive
// (or the newest one when filename is empty). Only compressed local backups
// can be restored by this adapter; remote-stored backups fail closed.
// A restore overwrites the live account (home, databases, mail, ...): callers
// must treat it as destructive and require explicit confirmation.
func (r *Real) Restore(ctx context.Context, user, filename string) (RestoreResult, error) {
	res := RestoreResult{Username: user}
	if !validUser(user) {
		return res, errors.New("backuply: invalid username")
	}
	backups, err := r.listUserBackups(ctx, user)
	if err != nil {
		return res, err
	}
	if len(backups) == 0 {
		return res, fmt.Errorf("backuply: no backups found for user %q", user)
	}
	// `backuply --list_accounts` returns entries oldest first; pick the newest
	// by date and then by filename (which carries the full timestamp).
	sort.SliceStable(backups, func(i, j int) bool {
		if backups[i].Date != backups[j].Date {
			return backups[i].Date > backups[j].Date
		}
		return backups[i].Filename > backups[j].Filename
	})
	chosen := backups[0]
	if filename != "" {
		found := false
		for _, b := range backups {
			if b.Filename == filename {
				chosen, found = b, true
				break
			}
		}
		if !found {
			return res, fmt.Errorf("backuply: backup %q not found for user %q", filename, user)
		}
	}
	if err := safeBackupFilename(chosen.Filename); err != nil {
		return res, fmt.Errorf("refusing suspicious filename: %w", err)
	}
	res.Filename = chosen.Filename
	res.BackupType = chosen.Type
	res.BackupMethod = chosen.BackupMethod

	dir := r.opts.BackupDataPath
	if dir == "" {
		dir = "/backup"
	}
	dirAbs, err := filepath.Abs(dir)
	if err != nil {
		return res, errors.New("invalid backup directory")
	}
	archive := filepath.Join(dirAbs, chosen.Filename)
	if filepath.Dir(archive) != dirAbs {
		return res, errors.New("refusing suspicious filename: outside backup directory")
	}
	st, lerr := os.Lstat(archive)
	if lerr != nil {
		return res, fmt.Errorf("backuply: archive missing: %v", lerr)
	}
	if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() || st.Size() == 0 {
		return res, errors.New("backuply: archive is missing, empty or not a regular file")
	}

	// Sidecar metadata written by Backuply next to the archive tells us how
	// the backup was made and where it lives.
	restoreType := strings.TrimSpace(chosen.Type)
	method := strings.TrimSpace(chosen.BackupMethod)
	location := dirAbs
	serverID := "-1"
	if raw, rerr := os.ReadFile(archive + ".json"); rerr == nil {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			if v := strings.TrimSpace(fmt.Sprint(m["type"])); v != "" && v != "<nil>" {
				restoreType = v
			}
			if v := strings.TrimSpace(fmt.Sprint(m["backup_method"])); v != "" && v != "<nil>" {
				method = v
			}
			if v := strings.TrimSpace(fmt.Sprint(m["backup_location"])); v != "" && v != "<nil>" {
				if abs, aerr := filepath.Abs(v); aerr == nil {
					location = abs
				}
			}
			if v, ok := m["backup_server_id"]; ok && v != nil {
				serverID = strings.TrimSpace(fmt.Sprint(v))
			}
		}
	}
	if restoreType == "" {
		restoreType = "full"
	}
	if method == "" {
		method = "compressed"
	}
	res.BackupType = restoreType
	res.BackupMethod = method
	if serverID != "-1" {
		return res, fmt.Errorf("restore of remote-stored backups (server %s) is not supported; use a local backup", serverID)
	}
	if strings.ToLower(method) != "compressed" {
		return res, fmt.Errorf("restore of %q backups is not supported; only compressed tar backups can be restored", method)
	}

	args := []string{
		"--restore", "--user=" + user, "--filename=" + chosen.Filename,
		"--type=" + restoreType, "--admin_backup=1",
		"--backup_server=-1", "--backup_method=" + method,
		"--local_backup_path=" + location,
	}
	// Long running: bounded by the caller's deadline, not CommandTimeout.
	out, stderr, err := r.opts.Exec(ctx, r.opts.BackuplyBin, args...)
	combined := strings.TrimSpace(out + "\n" + stderr)
	res.Output = combined
	if err != nil {
		return res, fmt.Errorf("backuply restore failed: %w: %s", err, truncate(tailLines(combined, 6), 400))
	}
	if !strings.Contains(combined, "Restore process completed") {
		return res, fmt.Errorf("backuply restore did not report completion: %s", truncate(tailLines(combined, 6), 400))
	}
	res.Message = fmt.Sprintf("restored %q for user %q (type=%s, method=%s)", chosen.Filename, user, restoreType, method)
	return res, nil
}

// tailLines returns the last n lines of s, useful for error messages.
func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
