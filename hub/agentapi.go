package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// resolveAgent identifies the server from either:
//   - an mTLS client certificate (CN = server ID), or
//   - X-Agent-Token header matching a server's enrollment token hash.
func (h *Hub) resolveAgent(r *http.Request) (serverID string, err error) {
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		// A presented certificate must be the current one; no token fallback.
		leaf := r.TLS.PeerCertificates[0]
		var id, status, serial string
		err := h.store.pool.QueryRow(r.Context(),
			`SELECT id::text, status, agent_cert_serial FROM servers WHERE id::text=$1`, leaf.Subject.CommonName).
			Scan(&id, &status, &serial)
		if err != nil || (serial != "" && serial != leaf.SerialNumber.Text(16)) {
			return "", errUnauthorized
		}
		if status == "disabled" {
			return "", errDisabled
		}
		return id, nil
	}
	token := strings.TrimSpace(r.Header.Get("X-Agent-Token"))
	if token != "" {
		var id string
		err := h.store.pool.QueryRow(r.Context(),
			`SELECT id::text FROM servers WHERE enroll_token_hash=$1 AND status <> 'disabled'
			   AND enroll_token_expires_at IS NOT NULL AND enroll_token_expires_at > now()`, hashToken(token)).Scan(&id)
		if err == nil {
			return id, nil
		}
	}
	return "", errUnauthorized
}

var (
	errUnauthorized = errors.New("unauthorized agent")
	errDisabled     = errors.New("server is disabled")
)

func authStatus(err error) int {
	if errors.Is(err, errDisabled) {
		return http.StatusForbidden
	}
	return http.StatusUnauthorized
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, proto.ErrorResponse{Error: err.Error()})
}

// handleAgentSync implements POST /agent/v1/sync.
func (h *Hub) handleAgentSync(w http.ResponseWriter, r *http.Request) {
	serverID, err := h.resolveAgent(r)
	if err != nil {
		writeErr(w, authStatus(err), err)
		return
	}
	var req proto.SyncRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid sync payload: %w", err))
		return
	}
	sanitize(&req)
	req.AgentVersion = truncate(req.AgentVersion, 64)
	if req.ProtocolVersion != proto.ProtocolVersion {
		writeErr(w, http.StatusUpgradeRequired, fmt.Errorf("protocol version %q not supported (hub uses %s)", req.ProtocolVersion, proto.ProtocolVersion))
		return
	}
	ctx := r.Context()
	srv, err := h.store.GetServer(ctx, serverID)
	if err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if srv.Status == "disabled" {
		writeErr(w, http.StatusForbidden, errors.New("server is disabled"))
		return
	}
	if err := h.store.IngestReport(ctx, serverID, req.AgentVersion, req.Report); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	desired, err := h.store.EffectiveDesired(ctx, serverID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	var desiredJobs []proto.DesiredJob
	for _, dt := range desired {
		desiredJobs = append(desiredJobs, proto.DesiredJob{
			JobName:      jobNameOfSpec(dt.Spec, dt.TemplateName),
			TemplateID:   dt.TemplateID,
			TemplateName: dt.TemplateName,
			Spec:         dt.Spec,
		})
	}
	cmds, err := h.dispatchCommands(ctx, serverID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	resp := proto.SyncResponse{
		ProtocolVersion: proto.ProtocolVersion,
		Server: proto.ServerConfig{
			ID:             srv.ID,
			Name:           srv.Name,
			BackupDataPath: srv.BackupDataPath,
			PollSeconds:    h.nextPollSeconds(serverID),
		},
		HubPublicKey:    h.keys.PublicKeyBase64(),
		DesiredJobs:     desiredJobs,
		Commands:        cmds,
		NextPollSeconds: h.nextPollSeconds(serverID),
	}
	writeJSON(w, http.StatusOK, resp)
}

func jobNameOfSpec(spec map[string]any, fallback string) string {
	if v, ok := spec["job_name"]; ok {
		if s := fmt.Sprint(v); s != "" && s != "<nil>" {
			return s
		}
	}
	return fallback
}

// dispatchCommands atomically claims pending commands for a server
// (FOR UPDATE SKIP LOCKED), signs them, and marks them dispatched.
func (h *Hub) dispatchCommands(ctx context.Context, serverID string) ([]proto.SignedCommand, error) {
	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id::text, type, args
		FROM commands
		WHERE server_id=$1 AND status='pending'
		  AND ((type = ANY($3::text[]) AND COALESCE(confirmed_at, created_at) > now() - make_interval(secs => $4))
		    OR (NOT (type = ANY($3::text[])) AND created_at > now() - make_interval(secs => $2)))
		ORDER BY created_at
		LIMIT 20
		FOR UPDATE SKIP LOCKED`, serverID, h.commandTTL.Seconds(), proto.DestructiveCommandTypes(), h.destructiveTTL.Seconds())
	if err != nil {
		return nil, err
	}
	type pending struct {
		id, typ string
		args    json.RawMessage
	}
	var list []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.typ, &p.args); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []proto.SignedCommand
	for _, p := range list {
		if !proto.IsAllowedCommandType(p.typ) {
			// Never sign a non-whitelisted command.
			if _, err := tx.Exec(ctx, `UPDATE commands SET status='rejected', error='command type not whitelisted', finished_at=now() WHERE id=$1`, p.id); err != nil {
				return nil, err
			}
			continue
		}
		if len(p.args) == 0 {
			p.args = json.RawMessage(`{}`)
		}
		// Sign the exact compact bytes the agent will receive.
		p.args = canonicalJSON(p.args)
		// issued_at is the delivery time: the agent rejects signatures older
		// than 15 minutes, however long the command waited in the queue.
		issued := time.Now().UTC().Truncate(time.Second)
		sig := h.keys.SignCommand(p.id, serverID, p.typ, p.args, issued)
		if _, err := tx.Exec(ctx, `UPDATE commands SET status='dispatched', dispatched_at=now(), signature=$2, key_id=$3, issued_at=$4 WHERE id=$1`,
			p.id, sig, h.keys.KeyID, issued); err != nil {
			return nil, err
		}
		out = append(out, proto.SignedCommand{
			ID: p.id, ServerID: serverID, Type: p.typ, Args: p.args,
			IssuedAt: issued, Signature: sig, KeyID: h.keys.KeyID,
		})
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// handleAgentCommandResult implements POST /agent/v1/commands/{id}/result.
func (h *Hub) handleAgentCommandResult(w http.ResponseWriter, r *http.Request) {
	serverID, err := h.resolveAgent(r)
	if err != nil {
		writeErr(w, authStatus(err), err)
		return
	}
	cmdID := r.PathValue("id")
	var res proto.CommandResultRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&res); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid result payload: %w", err))
		return
	}
	sanitize(&res)
	switch res.Status {
	case "succeeded", "failed", "rejected":
	default:
		writeErr(w, http.StatusBadRequest, errors.New("status must be succeeded, failed or rejected"))
		return
	}
	if res.FinishedAt.IsZero() {
		res.FinishedAt = time.Now().UTC()
	}
	ctx := r.Context()
	// Ensure the command belongs to this server and is dispatched.
	var cmdType, status, cmdArgs string
	err = h.store.pool.QueryRow(ctx, `SELECT type, status, args::text FROM commands WHERE id=$1 AND server_id=$2`, cmdID, serverID).Scan(&cmdType, &status, &cmdArgs)
	if err != nil {
		writeErr(w, http.StatusNotFound, errors.New("command not found"))
		return
	}
	if status != "dispatched" {
		writeErr(w, http.StatusConflict, fmt.Errorf("command status is %q, expected dispatched", status))
		return
	}
	tag, err := h.store.pool.Exec(ctx, `
		UPDATE commands SET status=$2, exit_code=$3, output=$4, error=$5, finished_at=$6
		WHERE id=$1 AND status='dispatched'`,
		cmdID, res.Status, res.ExitCode, truncate(res.Output, 64<<10), truncate(res.Error, 8<<10), res.FinishedAt)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeErr(w, http.StatusConflict, errors.New("command is no longer dispatched"))
		return
	}
	if cmdType == "oauth_start" {
		// Never persist a one-time OAuth authorization code after completion.
		_, _ = h.store.pool.Exec(ctx, `UPDATE commands SET args = args - 'auth_code' WHERE id=$1`, cmdID)
	}
	if res.Run != nil {
		details, _ := json.Marshal(res.Run.Details)
		if len(details) == 0 || string(details) == "null" {
			details = []byte("{}")
		}
		backupType := ""
		if v, ok := res.Run.Details["backup_type"]; ok && v != nil {
			backupType = fmt.Sprint(v)
		}
		_, err = h.store.pool.Exec(ctx, `
			INSERT INTO runs (server_id, kind, user_name, job_name, backup_type, status, started_at, finished_at, message, details)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			serverID, res.Run.Kind, res.Run.UserName, res.Run.JobName, backupType,
			res.Run.Status, res.Run.StartedAt, res.Run.FinishedAt, res.Run.Message, details)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
	} else if cmdType == proto.CmdBackupNow {
		details := []byte("{}")
		runUser := ""
		var a map[string]any
		if json.Unmarshal([]byte(cmdArgs), &a) == nil {
			if u, ok := a["user"].(string); ok {
				runUser = u
			}
		}
		_, _ = h.store.pool.Exec(ctx, `
			INSERT INTO runs (server_id, kind, user_name, status, started_at, finished_at, message, details)
			VALUES ($1,'backup_now',$2,$3,$4,$5,$6,$7)`,
			serverID, runUser, res.Status, res.StartedAt, res.FinishedAt, truncate(res.Output, 2000), details)
	}
	if res.Report != nil {
		if err := h.store.IngestReport(ctx, serverID, r.Header.Get("X-Agent-Version"), *res.Report); err != nil {
			// The command result itself was recorded; report ingest error.
			h.store.Audit(ctx, "system", "ingest_failed", "server", serverID, map[string]any{"error": err.Error()})
		}
	}
	_ = h.store.Audit(ctx, "agent:"+serverID, "command_result", "command", cmdID, map[string]any{
		"type": cmdType, "status": res.Status, "exit_code": res.ExitCode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// markFastPoll records that a dashboard client just viewed this server; the
// agent is asked to poll every 3 s while the window stays active.
func (h *Hub) markFastPoll(serverID string) {
	if h.fastPoll == nil {
		h.fastPoll = map[string]time.Time{}
	}
	h.fastMu.Lock()
	h.fastPoll[serverID] = time.Now().UTC().Add(20 * time.Second)
	h.fastMu.Unlock()
}

// nextPollSeconds returns the fast poll interval while a dashboard view is
// active, otherwise the configured default.
func (h *Hub) nextPollSeconds(serverID string) int {
	h.fastMu.Lock()
	defer h.fastMu.Unlock()
	if until, ok := h.fastPoll[serverID]; ok && until.After(time.Now().UTC()) {
		return 3
	}
	return h.pollSec
}

// handleAgentCertRotate issues a fresh client certificate to an agent that
// authenticates with its current mTLS certificate. The old certificate's
// serial is replaced atomically, so it stops working immediately.
func (h *Hub) handleAgentCertRotate(w http.ResponseWriter, r *http.Request) {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		writeErr(w, http.StatusUnauthorized, errors.New("client certificate required for cert rotation"))
		return
	}
	serverID, err := h.resolveAgent(r)
	if err != nil {
		writeErr(w, authStatus(err), err)
		return
	}
	ctx := r.Context()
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
	tag, err := h.store.pool.Exec(ctx, `UPDATE servers SET agent_cert_serial=$2, updated_at=now() WHERE id=$1 AND status <> 'disabled'`, serverID, serial)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeErr(w, http.StatusForbidden, errDisabled)
		return
	}
	h.svcAudit(ctx, nil, "agent_cert_rotate", "server", serverID, map[string]any{"serial": serial})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"agent_cert_pem": string(certPEM),
		"agent_key_pem":  string(keyPEM),
		"server_id":      serverID,
	})
}
