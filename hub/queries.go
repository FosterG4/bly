package main

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/gbackup/gbackup/proto"
	"github.com/jackc/pgx/v5"
)

func scanServer(row pgx.Row) (*Server, error) {
	var s Server
	var inventory, disk, jobs, restic, errs, warnings, accounts, destinations, restorePoints, tags, settings, tasks, logs []byte
	err := row.Scan(
		&s.ID, &s.ClientID, &s.ClientName, &s.GroupID, &s.GroupName,
		&s.Name, &s.Hostname, &s.Status, &s.LastSeenAt,
		&s.AgentVersion, &s.AdapterVersion, &s.AdapterMode, &s.Capabilities,
		&inventory, &s.BackuplyVersion, &s.Panel, &s.PanelVersion, &s.OS,
		&s.LicenseType, &s.LicenseStatus, &s.LicenseLicensedTo, &s.LicenseValidTill,
		&s.BackupDataPath, &disk, &jobs, &s.BackupStatusRaw, &s.TaskDBRaw,
		&restic, &errs, &warnings, &accounts, &destinations, &restorePoints,
		&tags, &s.Notes, &s.PanelHint, &s.InstallStatus, &s.InstallMessage, &s.InstallStepAt,
		&settings, &tasks, &s.TasksTotal, &logs,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(inventory, &s.Inventory)
	_ = json.Unmarshal(disk, &s.Disk)
	_ = json.Unmarshal(jobs, &s.Jobs)
	_ = json.Unmarshal(errs, &s.Errors)
	_ = json.Unmarshal(warnings, &s.Warnings)
	_ = json.Unmarshal(accounts, &s.Accounts)
	_ = json.Unmarshal(destinations, &s.Destinations)
	_ = json.Unmarshal(restorePoints, &s.RestorePoints)
	_ = json.Unmarshal(tags, &s.Tags)
	if s.Tags == nil {
		s.Tags = []string{}
	}
	_ = json.Unmarshal(settings, &s.Settings)
	if s.Settings == nil {
		s.Settings = map[string]any{}
	}
	_ = json.Unmarshal(tasks, &s.Tasks)
	if s.Tasks == nil {
		s.Tasks = []map[string]any{}
	}
	_ = json.Unmarshal(logs, &s.Logs)
	if s.Logs == nil {
		s.Logs = []map[string]any{}
	}
	if len(restic) > 0 && string(restic) != "null" {
		_ = json.Unmarshal(restic, &s.Restic)
	}
	if s.Capabilities == nil {
		s.Capabilities = []string{}
	}
	if s.Warnings == nil {
		s.Warnings = []string{}
	}
	if s.Disk == nil {
		s.Disk = []map[string]any{}
	}
	if s.Accounts == nil {
		s.Accounts = []map[string]any{}
	}
	if s.Destinations == nil {
		s.Destinations = []map[string]any{}
	}
	if s.RestorePoints == nil {
		s.RestorePoints = []map[string]any{}
	}
	if s.Jobs == nil {
		s.Jobs = []map[string]any{}
	}
	if s.Errors == nil {
		s.Errors = []map[string]any{}
	}
	if s.Inventory == nil {
		s.Inventory = map[string]any{}
	}
	return &s, nil
}

const serverSelect = `
SELECT s.id::text, s.client_id::text, c.name, COALESCE(s.group_id::text,''), COALESCE(g.name,''),
       s.name, s.hostname, s.status, s.last_seen_at,
       s.agent_version, s.adapter_version, s.adapter_mode, s.capabilities,
       s.inventory, s.backuply_version, s.panel, s.panel_version, s.os,
       s.license_type, s.license_status, s.license_licensed_to, s.license_valid_till,
       s.backup_data_path, s.disk, s.jobs, s.backup_status_raw, s.task_db_raw,
       s.restic, s.errors, s.warnings,
       s.accounts, s.destinations, s.restore_points,
       s.tags, s.notes, s.panel_hint, s.install_status, s.install_message, s.install_step_at, s.settings,
       s.tasks, s.tasks_total, s.logs
FROM servers s
JOIN clients c ON c.id = s.client_id
LEFT JOIN groups g ON g.id = s.group_id`

func (st *Store) ListServers(ctx context.Context, clientID string) ([]Server, error) {
	q := serverSelect
	args := []any{}
	if clientID != "" {
		q += " WHERE s.client_id = $1"
		args = append(args, clientID)
	}
	q += " ORDER BY c.name, s.name"
	rows, err := st.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Server
	for rows.Next() {
		s, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (st *Store) GetServer(ctx context.Context, id string) (*Server, error) {
	s, err := scanServer(st.pool.QueryRow(ctx, serverSelect+" WHERE s.id = $1", id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	return s, err
}

func (st *Store) ListClients(ctx context.Context) ([]Client, error) {
	rows, err := st.pool.Query(ctx, `SELECT id::text, name, notes, created_at FROM clients ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Client
	for rows.Next() {
		var c Client
		if err := rows.Scan(&c.ID, &c.Name, &c.Notes, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (st *Store) ListGroups(ctx context.Context, clientID string) ([]Group, error) {
	q := `SELECT g.id::text, g.client_id::text, c.name, g.name FROM groups g JOIN clients c ON c.id = g.client_id`
	args := []any{}
	if clientID != "" {
		q += ` WHERE g.client_id = $1`
		args = append(args, clientID)
	}
	q += ` ORDER BY c.name, g.name`
	rows, err := st.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Group
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.ClientID, &g.ClientName, &g.Name); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (st *Store) ListTemplates(ctx context.Context, clientID string) ([]Template, error) {
	q := `SELECT t.id::text, COALESCE(t.client_id::text,''), COALESCE(c.name,''), t.name, t.description, t.spec, t.created_at, t.updated_at
	      FROM templates t LEFT JOIN clients c ON c.id = t.client_id`
	args := []any{}
	if clientID != "" {
		q += ` WHERE t.client_id = $1 OR t.client_id IS NULL`
		args = append(args, clientID)
	}
	q += ` ORDER BY t.name`
	rows, err := st.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		var t Template
		var spec []byte
		if err := rows.Scan(&t.ID, &t.ClientID, &t.ClientName, &t.Name, &t.Description, &spec, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(spec, &t.Spec)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (st *Store) GetTemplate(ctx context.Context, id string) (*Template, error) {
	var t Template
	var spec []byte
	err := st.pool.QueryRow(ctx, `SELECT t.id::text, COALESCE(t.client_id::text,''), COALESCE(c.name,''), t.name, t.description, t.spec, t.created_at, t.updated_at
		FROM templates t LEFT JOIN clients c ON c.id = t.client_id WHERE t.id=$1`, id).
		Scan(&t.ID, &t.ClientID, &t.ClientName, &t.Name, &t.Description, &spec, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(spec, &t.Spec)
	return &t, nil
}

const assignmentSelect = `
SELECT a.id::text, a.template_id::text, t.name, COALESCE(a.group_id::text,''), COALESCE(g.name,''),
       COALESCE(a.server_id::text,''), COALESCE(s.name,''),
       COALESCE(a.canary_server_id::text,''), COALESCE(cs.name,''),
       a.promoted, a.enabled, t.spec, a.rollout_canary
FROM assignments a
JOIN templates t ON t.id = a.template_id
LEFT JOIN groups g ON g.id = a.group_id
LEFT JOIN servers s ON s.id = a.server_id
LEFT JOIN servers cs ON cs.id = a.canary_server_id`

func (st *Store) ListAssignments(ctx context.Context) ([]Assignment, error) {
	rows, err := st.pool.Query(ctx, assignmentSelect+" ORDER BY t.name, a.created_at")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Assignment
	for rows.Next() {
		var a Assignment
		var spec []byte
		if err := rows.Scan(&a.ID, &a.TemplateID, &a.TemplateName, &a.GroupID, &a.GroupName,
			&a.ServerID, &a.ServerName, &a.CanaryServerID, &a.CanaryName, &a.Promoted, &a.Enabled, &spec, &a.RolloutCanary); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(spec, &a.Spec)
		out = append(out, a)
	}
	return out, rows.Err()
}

// EffectiveDesired returns the desired jobs for a server, applying assignment
// targeting (server, group with canary rollout) and assignment enabled state.
func (st *Store) EffectiveDesired(ctx context.Context, serverID string) ([]DesiredTemplate, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT t.id::text, t.name, t.spec, a.id::text,
		       COALESCE(a.canary_server_id::text,''), a.promoted, a.rollout_canary
		FROM servers s
		JOIN assignments a ON a.enabled AND (
			a.server_id = s.id
			OR (a.group_id IS NOT NULL AND a.group_id = s.group_id)
		)
		JOIN templates t ON t.id = a.template_id
			AND (t.client_id IS NULL OR t.client_id = s.client_id)
		WHERE s.id = $1
		ORDER BY (a.server_id IS NULL), a.created_at, t.name`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DesiredTemplate
	seen := map[string]bool{}
	// One desired job per name: a direct server assignment wins over a group
	// assignment, then the oldest wins.
	seenName := map[string]bool{}
	for rows.Next() {
		var dt DesiredTemplate
		var spec []byte
		var assignmentID, canaryServerID string
		var promoted, rolloutCanary bool
		if err := rows.Scan(&dt.TemplateID, &dt.TemplateName, &spec, &assignmentID, &canaryServerID, &promoted, &rolloutCanary); err != nil {
			return nil, err
		}
		dt.AssignmentID = assignmentID
		_ = json.Unmarshal(spec, &dt.Spec)
		if dt.TemplateID == "" || seen[dt.TemplateID] {
			continue
		}
		// Canary: group assignment with a canary server that is not promoted
		// only targets the canary server.
		if rolloutCanary && !promoted {
			if canaryServerID != serverID {
				continue
			}
		}
		seen[dt.TemplateID] = true
		name := jobNameOfSpec(dt.Spec, dt.TemplateName)
		if seenName[name] {
			continue
		}
		seenName[name] = true
		out = append(out, dt)
	}
	return out, rows.Err()
}

type DesiredTemplate struct {
	AssignmentID string
	TemplateID   string
	TemplateName string
	Spec         map[string]any
}

func (st *Store) ListDrift(ctx context.Context) ([]Drift, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT d.server_id::text, s.name, COALESCE(d.template_id::text,''), d.job_name, d.kind, d.detail, d.updated_at
		FROM job_drift d JOIN servers s ON s.id = d.server_id
		ORDER BY s.name, d.job_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Drift
	for rows.Next() {
		var d Drift
		var detail []byte
		if err := rows.Scan(&d.ServerID, &d.ServerName, &d.TemplateID, &d.JobName, &d.Kind, &detail, &d.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(detail, &d.Detail)
		out = append(out, d)
	}
	return out, rows.Err()
}

func (st *Store) ListRuns(ctx context.Context, serverID string, limit int) ([]Run, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT r.id::text, r.server_id::text, s.name, r.kind, r.external_key, r.user_name, r.job_name,
	             r.backup_type, r.status, r.started_at, r.started_raw, r.finished_at, r.size, r.message, r.details, r.created_at
	      FROM runs r JOIN servers s ON s.id = r.server_id`
	args := []any{}
	if serverID != "" {
		q += ` WHERE r.server_id = $1`
		args = append(args, serverID)
	}
	q += ` ORDER BY COALESCE(r.started_at, r.created_at) DESC LIMIT $` + itoa(len(args)+1)
	args = append(args, limit)
	rows, err := st.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var details []byte
		if err := rows.Scan(&r.ID, &r.ServerID, &r.ServerName, &r.Kind, &r.ExternalKey, &r.UserName,
			&r.JobName, &r.BackupType, &r.Status, &r.StartedAt, &r.StartedRaw, &r.FinishedAt, &r.Size, &r.Message, &details, &r.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(details, &r.Details)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (st *Store) ListCommands(ctx context.Context, serverID string, limit int) ([]Command, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT c.id::text, c.server_id::text, s.name, c.type, c.args, c.status, c.confirmed,
	             c.signature, c.key_id, c.issued_at, c.dispatched_at, c.finished_at, c.exit_code,
	             c.output, c.error, c.requested_by, c.created_at
	      FROM commands c JOIN servers s ON s.id = c.server_id`
	args := []any{}
	if serverID != "" {
		q += ` WHERE c.server_id = $1`
		args = append(args, serverID)
	}
	q += ` ORDER BY c.created_at DESC LIMIT $` + itoa(len(args)+1)
	args = append(args, limit)
	rows, err := st.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Command
	for rows.Next() {
		var c Command
		var argsRaw []byte
		if err := rows.Scan(&c.ID, &c.ServerID, &c.ServerName, &c.Type, &argsRaw, &c.Status, &c.Confirmed,
			&c.Signature, &c.KeyID, &c.IssuedAt, &c.DispatchedAt, &c.FinishedAt, &c.ExitCode,
			&c.Output, &c.Error, &c.RequestedBy, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.ArgsRaw = string(argsRaw)
		_ = json.Unmarshal(argsRaw, &c.Args)
		c.Destructive = proto.IsDestructiveCommandType(c.Type)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (st *Store) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := st.pool.Query(ctx, `SELECT id, at, actor, action, entity_type, entity_id, detail FROM audit_log ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var a AuditEntry
		var detail []byte
		if err := rows.Scan(&a.ID, &a.At, &a.Actor, &a.Action, &a.EntityType, &a.EntityID, &detail); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(detail, &a.Detail)
		out = append(out, a)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// Alert thresholds (overridable via env).
type AlertConfig struct {
	HeartbeatAfter   time.Duration
	BackupFreshAfter time.Duration
	DiskFreePercent  float64
	// FailedWindow is how long a backup failure keeps raising an alert.
	FailedWindow time.Duration
	// MissedGrace is how long after a scheduled fire time the hub waits for a
	// successful backup before reporting a missed schedule.
	MissedGrace time.Duration
}

func defaultAlertConfig() AlertConfig {
	return AlertConfig{
		HeartbeatAfter:   15 * time.Minute,
		BackupFreshAfter: 36 * time.Hour,
		DiskFreePercent:  10,
		FailedWindow:     24 * time.Hour,
		MissedGrace:      2 * time.Minute,
	}
}
