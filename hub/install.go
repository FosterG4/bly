package main

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/gbackup/gbackup/proto"
)

//go:embed install.sh.tmpl
var installScriptTemplate string

// installInfo is returned when an install command is created. The token is a
// one-time enrollment credential; only its hash is stored.
type installInfo struct {
	ServerID              string    `json:"server_id"`
	Token                 string    `json:"token"`
	Command               string    `json:"command"`
	UninstallCommand      string    `json:"uninstall_command"`
	LocalUninstallCommand string    `json:"local_uninstall_command"`
	ExpiresAt             time.Time `json:"expires_at"`
}

// installBase is the URL the installer downloads the script, the agent binary
// and posts reports to. It is GBACKUP_INSTALL_BASE when set (e.g. the public
// dashboard domain behind Caddy), otherwise the hub public URL.
func (h *Hub) installBase() string {
	if b := strings.TrimSpace(h.installBaseURL); b != "" {
		return strings.TrimRight(b, "/")
	}
	return strings.TrimRight(h.hubURL, "/")
}

func renderInstallScript(hubURL, baseURL, caPEM string) string {
	return strings.NewReplacer(
		"@@HUB_URL@@", hubURL,
		"@@BASE_URL@@", baseURL,
		"@@CA_PEM@@", strings.TrimSpace(caPEM),
	).Replace(installScriptTemplate)
}

// svcIssueInstallToken creates a fresh one-time install token for a server and
// invalidates any previous unused ones, returning the copy-paste command.
func (h *Hub) svcIssueInstallToken(ctx context.Context, u *User, serverID string) (installInfo, error) {
	if !uuidRe.MatchString(serverID) {
		return installInfo{}, errBadRequest("validation", "invalid server id")
	}
	srv, err := h.store.GetServer(ctx, serverID)
	if err != nil {
		return installInfo{}, err
	}
	token, hash := randomToken()
	ttl := h.installTTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	expires := time.Now().UTC().Add(ttl)

	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		return installInfo{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE install_tokens SET expires_at = now() WHERE server_id = $1 AND used_at IS NULL AND expires_at > now()`, serverID); err != nil {
		return installInfo{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO install_tokens (server_id, token_hash, expires_at) VALUES ($1, $2, $3)`, serverID, hash, expires); err != nil {
		return installInfo{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE servers SET install_status = 'waiting', install_message = '', install_step_at = now(), updated_at = now() WHERE id = $1 AND last_seen_at IS NULL`, serverID); err != nil {
		return installInfo{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return installInfo{}, err
	}
	base := h.installBase()
	if u != nil {
		h.svcAudit(ctx, u, "server_install_token", "server", serverID, map[string]any{"name": srv.Name, "expires_at": expires})
	}
	return installInfo{
		ServerID:              serverID,
		Token:                 token,
		Command:               fmt.Sprintf("curl -fsSL %s/install.sh | sudo bash -s -- --token=%s", base, token),
		UninstallCommand:      fmt.Sprintf("curl -fsSL %s/install.sh | sudo bash -s -- --uninstall", base),
		LocalUninstallCommand: "sudo gbackup-agent-uninstall",
		ExpiresAt:             expires,
	}, nil
}

// GET /install.sh — public installer script with the hub URL and CA baked in.
func (h *Hub) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	script := renderInstallScript(h.hubURL, h.installBase(), string(h.keys.CACertPEM))
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, script)
}

// GET /install/agent — public agent binary (linux/amd64) served from the hub
// image. The install token gates enrollment, not the binary download.
func (h *Hub) handleInstallAgent(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(h.agentBinaryPath)
	if path == "" {
		http.Error(w, "agent binary not configured on this hub", http.StatusNotFound)
		return
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		http.Error(w, "agent binary not available", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="gbackup-agent"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, path)
}

// GET /install/agent.sha256 — SHA-256 of the served agent binary; install.sh
// verifies the download before installing it.
func (h *Hub) handleInstallAgentChecksum(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSpace(h.agentBinaryPath)
	if path == "" {
		http.Error(w, "agent binary not configured on this hub", http.StatusNotFound)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.Error(w, "agent binary not available", http.StatusNotFound)
		return
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, hex.EncodeToString(sum.Sum(nil))+"  gbackup-agent\n")
}

// POST /agent/v1/enroll — exchange a one-time install token for a client
// certificate (mTLS). The token is consumed on success; the new certificate
// supersedes any previous serial for the server.
func (h *Hub) handleAgentEnroll(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Agent-Token"))
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing X-Agent-Token"})
		return
	}
	ctx := r.Context()
	hash := hashToken(token)
	var tokenID, serverID, name, status string
	var expiresAt time.Time
	var usedAt *time.Time
	err := h.store.pool.QueryRow(ctx, `
		SELECT t.id::text, t.server_id::text, t.expires_at, t.used_at, s.status, s.name
		FROM install_tokens t JOIN servers s ON s.id = t.server_id
		WHERE t.token_hash = $1`, hash).Scan(&tokenID, &serverID, &expiresAt, &usedAt, &status, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unknown install token — generate a new install command in the dashboard"})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if usedAt != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "install token already used — generate a new install command in the dashboard"})
		return
	}
	if time.Now().UTC().After(expiresAt) {
		writeJSON(w, http.StatusGone, map[string]any{"error": "install token expired — generate a new install command in the dashboard"})
		return
	}
	if status == "disabled" {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "server is disabled"})
		return
	}
	certPEM, keyPEM, err := generateAgentCert(h.keys.CACertPEM, h.keys.CAKeyPEM, serverID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	serial, err := certSerial(certPEM)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE install_tokens SET used_at = now() WHERE id = $1 AND used_at IS NULL`, tokenID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if tag.RowsAffected() != 1 {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "install token already used — generate a new install command in the dashboard"})
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE servers SET agent_cert_serial = $2, enroll_token_hash = NULL, enroll_token_expires_at = NULL,
			install_status = 'enrolled', install_message = 'agent enrolled; waiting for first sync',
			install_step_at = now(), updated_at = now()
		WHERE id = $1`, serverID, serial); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	log.Printf("[hub] agent enrolled server %s (%s)", serverID, name)
	h.svcAudit(ctx, nil, "agent_enroll", "server", serverID, map[string]any{"name": name, "via": "install_token"})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"server_id":        serverID,
		"server_name":      name,
		"agent_cert_pem":   string(certPEM),
		"agent_key_pem":    string(keyPEM),
		"hub_public_key":   h.keys.PublicKeyBase64(),
		"protocol_version": proto.ProtocolVersion,
	})
}

// POST /agent/v1/install-report — best-effort progress from install.sh so the
// dashboard can show what failed and how to fix it. Authenticated by the same
// install token (allowed before and after it is consumed).
func (h *Hub) handleAgentInstallReport(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Agent-Token"))
	if token == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "missing X-Agent-Token"})
		return
	}
	var in struct {
		Status  string `json:"status"`
		Step    string `json:"step"`
		Message string `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON"})
		return
	}
	st := strings.ToLower(strings.TrimSpace(in.Status))
	switch st {
	case "running", "failed", "installed":
	default:
		st = "running"
	}
	step := sanitizeStr(in.Step, 40)
	msg := sanitizeStr(in.Message, 400)
	full := step
	if msg != "" {
		if full != "" {
			full += ": "
		}
		full += msg
	}
	ctx := r.Context()
	var serverID string
	var expiresAt time.Time
	err := h.store.pool.QueryRow(ctx, `
		SELECT t.server_id::text, t.expires_at FROM install_tokens t
		WHERE t.token_hash = $1 ORDER BY t.created_at DESC LIMIT 1`, hashToken(token)).Scan(&serverID, &expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unknown install token"})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if time.Now().UTC().After(expiresAt.Add(24 * time.Hour)) {
		writeJSON(w, http.StatusGone, map[string]any{"error": "install token expired"})
		return
	}
	if _, err := h.store.pool.Exec(ctx, `
		UPDATE servers SET install_status = $2, install_message = $3, install_step_at = now()
		WHERE id = $1 AND last_seen_at IS NULL`, serverID, st, truncate(full, 500)); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// sanitizeStr trims control characters and caps a user-provided string.
func sanitizeStr(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, s))
	if len(s) > max {
		s = s[:max]
	}
	return s
}
