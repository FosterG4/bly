package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Download backups: the agent fetches the archive from Backuply (panel bridge)
// and uploads it to the hub, which spools it briefly and serves it to the
// dashboard. The hub never connects to a server.

var (
	downloadFilenameRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,200}$`)
	downloadServerIDRe   = regexp.MustCompile(`^-?[0-9]{1,10}$`)
	backupDownloadUserRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

func downloadDir() string {
	if v := strings.TrimSpace(os.Getenv("GBACKUP_DOWNLOAD_DIR")); v != "" {
		return v
	}
	return filepath.Join(os.TempDir(), "gbackup-downloads")
}

func maxDownloadBytes() int64 {
	if v := strings.TrimSpace(os.Getenv("GBACKUP_MAX_DOWNLOAD_BYTES")); v != "" {
		if n, err := parseInt64(v); err == nil && n > 0 {
			return n
		}
	}
	return 8 << 30
}

func parseInt64(s string) (int64, error) {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errors.New("not a number")
		}
		n = n*10 + int64(c-'0')
		if n > 1<<60 {
			return 0, errors.New("too large")
		}
	}
	if s == "" {
		return 0, errors.New("empty")
	}
	return n, nil
}

func downloadTTL() time.Duration {
	return envDur("GBACKUP_DOWNLOAD_TTL", 2*time.Hour)
}

// cleanupDownloads removes spooled archives older than the TTL.
func cleanupDownloads(now time.Time) {
	dir := downloadDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := now.Add(-downloadTTL())
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".bin") {
			continue
		}
		if st, err := e.Info(); err == nil && st.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// handleAgentDownloadUpload receives a downloaded backup archive from the
// agent for a dispatched download_backup command and spools it on the hub.
func (h *Hub) handleAgentDownloadUpload(w http.ResponseWriter, r *http.Request) {
	serverID, err := h.resolveAgent(r)
	if err != nil {
		writeErr(w, authStatus(err), err)
		return
	}
	cmdID := r.PathValue("id")
	ctx := r.Context()
	var cmdType, status string
	if err := h.store.pool.QueryRow(ctx, `SELECT type, status FROM commands WHERE id=$1 AND server_id=$2`, cmdID, serverID).Scan(&cmdType, &status); err != nil {
		writeErr(w, http.StatusNotFound, errors.New("command not found"))
		return
	}
	if cmdType != "download_backup" || status != "dispatched" {
		writeErr(w, http.StatusConflict, errors.New("command is not a dispatched download_backup"))
		return
	}
	dir := downloadDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	cleanupDownloads(time.Now().UTC())
	tmp, err := os.CreateTemp(dir, ".upload-*.tmp")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	_ = tmp.Chmod(0o600)
	limit := maxDownloadBytes()
	n, copyErr := io.Copy(tmp, io.LimitReader(r.Body, limit+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil || n > limit {
		_ = os.Remove(tmp.Name())
		writeErr(w, http.StatusBadRequest, errors.New("upload failed or exceeds the download size limit"))
		return
	}
	final := filepath.Join(dir, cmdID+".bin")
	if err := os.Rename(tmp.Name(), final); err != nil {
		_ = os.Remove(tmp.Name())
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "size": n})
}

// handleAPIDownload serves a spooled backup archive to an authenticated admin.
func (h *Hub) handleAPIDownload(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if u == nil || !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	ctx := r.Context()
	cmdID := r.PathValue("id")
	var cmdType, status, argsRaw string
	if err := h.store.pool.QueryRow(ctx, `SELECT type, status, args::text FROM commands WHERE id=$1`, cmdID).Scan(&cmdType, &status, &argsRaw); err != nil {
		writeAPIError(w, apiNotFound("download not found"))
		return
	}
	if cmdType != "download_backup" || status != "succeeded" {
		writeAPIError(w, apiNotFound("download not available"))
		return
	}
	name := "backup.tar.gz"
	var args map[string]any
	if json.Unmarshal([]byte(argsRaw), &args) == nil {
		if f, ok := args["filename"].(string); ok && downloadFilenameRe.MatchString(f) {
			name = f
		}
	}
	cleanupDownloads(time.Now().UTC())
	path := filepath.Join(downloadDir(), cmdID+".bin")
	f, err := os.Open(path)
	if err != nil {
		writeAPIError(w, apiNotFound("download file is missing or expired — download it again"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, st.ModTime(), f)
}
