package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

const maxAPILimit = 200

// cursor is an opaque JSON payload encoded as base64url.
type cursor struct {
	T  time.Time `json:"t"`
	ID string    `json:"id"`
}

func encodeCursor(c cursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(s string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, errBadRequest("validation", "invalid cursor")
	}
	var c cursor
	if err := json.Unmarshal(raw, &c); err != nil || c.ID == "" {
		return nil, errBadRequest("validation", "invalid cursor")
	}
	return &c, nil
}

func parseAPILimit(r *http.Request, def int) (int, error) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxAPILimit {
		return 0, errBadRequest("validation", fmt.Sprintf("limit must be between 1 and %d", maxAPILimit))
	}
	return n, nil
}

func apiRunFilters(r *http.Request) (status, kind, q string) {
	qq := r.URL.Query()
	return strings.TrimSpace(qq.Get("status")), strings.TrimSpace(qq.Get("kind")), strings.TrimSpace(qq.Get("q"))
}

// listRunsPage returns runs ordered by (COALESCE(started_at, created_at), id)
// descending, filtered server-side.
func (st *Store) listRunsPage(ctx context.Context, serverID, status, kind, q string, cur *cursor, limit int) ([]Run, *cursor, error) {
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if serverID != "" {
		add("r.server_id = $%d", serverID)
	}
	if status != "" {
		add("lower(r.status) = lower($%d)", status)
	}
	if kind != "" {
		add("lower(r.kind) = lower($%d)", kind)
	}
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(r.job_name ILIKE $%d OR r.user_name ILIKE $%d OR r.message ILIKE $%d OR s.name ILIKE $%d)", n, n, n, n))
	}
	if cur != nil {
		args = append(args, cur.T, cur.ID)
		n := len(args)
		where = append(where, fmt.Sprintf("(COALESCE(r.started_at, r.created_at), r.id) < ($%d, $%d::uuid)", n-1, n))
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(`
		SELECT r.id::text, r.server_id::text, s.name, r.kind, r.external_key, r.user_name, r.job_name,
		       r.backup_type, r.status, r.started_at, r.started_raw, r.finished_at, r.size, r.message, r.details, r.created_at
		FROM runs r JOIN servers s ON s.id = r.server_id
		WHERE %s
		ORDER BY COALESCE(r.started_at, r.created_at) DESC, r.id DESC
		LIMIT $%d`, strings.Join(where, " AND "), len(args))
	rows, err := st.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Run{}
	for rows.Next() {
		var r Run
		var details []byte
		if err := rows.Scan(&r.ID, &r.ServerID, &r.ServerName, &r.Kind, &r.ExternalKey, &r.UserName,
			&r.JobName, &r.BackupType, &r.Status, &r.StartedAt, &r.StartedRaw, &r.FinishedAt, &r.Size, &r.Message, &details, &r.CreatedAt); err != nil {
			return nil, nil, err
		}
		_ = json.Unmarshal(details, &r.Details)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *cursor
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		t := last.CreatedAt
		if last.StartedAt != nil {
			t = *last.StartedAt
		}
		next = &cursor{T: t, ID: last.ID}
	}
	return out, next, nil
}

func (st *Store) listCommandsPage(ctx context.Context, serverID, status, typ, q string, cur *cursor, limit int) ([]Command, *cursor, error) {
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if serverID != "" {
		add("c.server_id = $%d", serverID)
	}
	if status != "" {
		add("lower(c.status) = lower($%d)", status)
	}
	if typ != "" {
		add("lower(c.type) = lower($%d)", typ)
	}
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(c.type ILIKE $%d OR s.name ILIKE $%d OR c.type ILIKE $%d)", n, n, n))
	}
	if cur != nil {
		args = append(args, cur.T, cur.ID)
		n := len(args)
		where = append(where, fmt.Sprintf("(c.created_at, c.id) < ($%d, $%d::uuid)", n-1, n))
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(`
		SELECT c.id::text, c.server_id::text, s.name, c.type, c.args, c.status, c.confirmed,
		       c.signature, c.key_id, c.issued_at, c.dispatched_at, c.finished_at, c.exit_code,
		       c.output, c.error, c.requested_by, c.created_at
		FROM commands c JOIN servers s ON s.id = c.server_id
		WHERE %s
		ORDER BY c.created_at DESC, c.id DESC
		LIMIT $%d`, strings.Join(where, " AND "), len(args))
	rows, err := st.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Command{}
	for rows.Next() {
		var c Command
		var argsRaw []byte
		if err := rows.Scan(&c.ID, &c.ServerID, &c.ServerName, &c.Type, &argsRaw, &c.Status, &c.Confirmed,
			&c.Signature, &c.KeyID, &c.IssuedAt, &c.DispatchedAt, &c.FinishedAt, &c.ExitCode,
			&c.Output, &c.Error, &c.RequestedBy, &c.CreatedAt); err != nil {
			return nil, nil, err
		}
		c.ArgsRaw = string(argsRaw)
		_ = json.Unmarshal(argsRaw, &c.Args)
		c.Destructive = proto.IsDestructiveCommandType(c.Type)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *cursor
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = &cursor{T: last.CreatedAt, ID: last.ID}
	}
	return out, next, nil
}

func (st *Store) listAuditPage(ctx context.Context, actor, action, entityType, q string, cur *cursor, limit int) ([]AuditEntry, *cursor, error) {
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if actor != "" {
		add("actor = $%d", actor)
	}
	if action != "" {
		add("action = $%d", action)
	}
	if entityType != "" {
		add("entity_type = $%d", entityType)
	}
	if q != "" {
		args = append(args, "%"+q+"%")
		n := len(args)
		where = append(where, fmt.Sprintf("(actor ILIKE $%d OR action ILIKE $%d OR entity_type ILIKE $%d OR entity_id ILIKE $%d)", n, n, n, n))
	}
	if cur != nil {
		args = append(args, cur.ID)
		where = append(where, fmt.Sprintf("id < $%d::bigint", len(args)))
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(`SELECT id, at, actor, action, entity_type, entity_id, detail FROM audit_log WHERE %s ORDER BY id DESC LIMIT $%d`,
		strings.Join(where, " AND "), len(args))
	rows, err := st.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		var detail []byte
		if err := rows.Scan(&a.ID, &a.At, &a.Actor, &a.Action, &a.EntityType, &a.EntityID, &detail); err != nil {
			return nil, nil, err
		}
		_ = json.Unmarshal(detail, &a.Detail)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var next *cursor
	if len(out) > limit {
		out = out[:limit]
		next = &cursor{ID: strconv.FormatInt(out[len(out)-1].ID, 10)}
	}
	return out, next, nil
}
