package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// IngestReport stores the actual state reported by an agent, updates inventory,
// upserts observed backup runs, and recomputes drift for that server.
func (st *Store) IngestReport(ctx context.Context, serverID, agentVersion string, rep proto.Report) error {
	invJSON, _ := json.Marshal(rep.Inventory)
	diskJSON, _ := json.Marshal(rep.Disk)
	jobsJSON, _ := json.Marshal(rep.Jobs)
	errsJSON, _ := json.Marshal(rep.Errors)
	warnsJSON, _ := json.Marshal(rep.Warnings)
	if rep.Disk == nil {
		diskJSON = []byte("[]")
	}
	if rep.Jobs == nil {
		jobsJSON = []byte("[]")
	}
	if rep.Errors == nil {
		errsJSON = []byte("[]")
	}
	if rep.Warnings == nil {
		warnsJSON = []byte("[]")
	}
	if rep.Capabilities == nil {
		rep.Capabilities = []string{}
	}
	var resticJSON []byte
	if rep.Restic != nil {
		resticJSON, _ = json.Marshal(rep.Restic)
	}
	// Mark errors as observed runs so they show in history/alerts.
	now := time.Now().UTC()
	_, err := st.pool.Exec(ctx, `
		UPDATE servers SET
			hostname = $2,
			status = CASE WHEN status='disabled' THEN 'disabled' ELSE 'active' END,
			last_seen_at = $3,
			agent_version = $4,
			adapter_version = $5,
			adapter_mode = $6,
			capabilities = $7,
			inventory = $8,
			backuply_version = $9,
			panel = $10,
			panel_version = $11,
			os = $12,
			license_type = $13,
			license_status = $14,
			license_licensed_to = $15,
			license_valid_till = $16,
			backup_data_path = $17,
			disk = $18,
			jobs = $19,
			backup_status_raw = $20,
			task_db_raw = $21,
			restic = $22,
			errors = $23,
			warnings = $24,
			updated_at = now()
		WHERE id = $1`,
		serverID, rep.Inventory.Hostname, now, agentVersion, rep.Adapter.Version, rep.Adapter.Mode,
		stringArray(rep.Capabilities), invJSON,
		rep.Inventory.BackuplyVersion, rep.Inventory.Panel, rep.Inventory.PanelVersion, rep.Inventory.OS,
		rep.Inventory.License.Type, rep.Inventory.License.Status, rep.Inventory.License.LicensedTo, rep.Inventory.License.ValidTill,
		rep.Inventory.BackupDataPath, diskJSON, jobsJSON, rep.BackupStatusRaw, rep.TaskDBRaw,
		resticJSON, errsJSON, warnsJSON,
	)
	if err != nil {
		return fmt.Errorf("update server state: %w", err)
	}

	// Upsert backup runs observed on the server.
	for _, r := range rep.BackupRuns {
		if r.ExternalKey == "" {
			continue
		}
		_, err := st.pool.Exec(ctx, `
			INSERT INTO runs (server_id, kind, external_key, user_name, job_name, backup_type, status, started_at, started_raw, size)
			VALUES ($1,'backup',$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (server_id, external_key) WHERE external_key <> ''
			DO UPDATE SET status=EXCLUDED.status, size=EXCLUDED.size, started_at=COALESCE(EXCLUDED.started_at, runs.started_at)`,
			serverID, r.ExternalKey, r.User, r.Job, r.Type, r.Status, r.StartedAt, r.StartedRaw, r.Size)
		if err != nil {
			return fmt.Errorf("upsert run: %w", err)
		}
	}
	// Drift is derived data: a failure here must not block command delivery.
	if err := st.RecomputeDrift(ctx, serverID); err != nil {
		log.Printf("[hub] recompute drift for %s: %v", serverID, err)
	}
	return nil
}

func stringArray(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// RecomputeDrift compares desired templates for a server against observed jobs
// and rewrites job_drift rows for that server.
func (st *Store) RecomputeDrift(ctx context.Context, serverID string) error {
	desired, err := st.EffectiveDesired(ctx, serverID)
	if err != nil {
		return err
	}
	srv, err := st.GetServer(ctx, serverID)
	if err != nil {
		return err
	}
	actualByName := map[string]map[string]any{}
	for _, j := range srv.Jobs {
		if name, _ := j["name"].(string); name != "" {
			actualByName[name] = j
		}
	}
	tx, err := st.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Serialise recomputes of one server (sync, background loop, UI).
	if _, err := tx.Exec(ctx, `SELECT 1 FROM servers WHERE id=$1 FOR UPDATE`, serverID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM job_drift WHERE server_id=$1`, serverID); err != nil {
		return err
	}

	desiredNames := map[string]bool{}
	for _, dt := range desired {
		jobName := fmt.Sprint(dt.Spec["job_name"])
		if jobName == "" || jobName == "<nil>" {
			jobName = dt.TemplateName
		}
		desiredNames[jobName] = true
		actual, ok := actualByName[jobName]
		if !ok {
			// If the adapter cannot apply jobs (undocumented API), mark unsupported.
			kind := "missing"
			detail := map[string]any{"template": dt.TemplateName}
			if srv.AdapterMode == "real" && !contains(srv.Capabilities, "job_api") {
				kind = "unsupported"
				detail["reason"] = "Backuply job API not mapped in adapter (run Step 0 discovery or create the job in the Backuply UI with this exact name)"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO job_drift(server_id, template_id, job_name, kind, detail) VALUES ($1,$2,$3,$4,$5)`,
				serverID, dt.TemplateID, jobName, kind, mustJSON(detail)); err != nil {
				return err
			}
			continue
		}
		// Compare enabled state.
		if enabled, has := actual["enabled"]; has {
			if want, _ := dt.Spec["enabled"].(bool); want && !truthy(enabled) {
				if _, err := tx.Exec(ctx, `INSERT INTO job_drift(server_id, template_id, job_name, kind, detail) VALUES ($1,$2,$3,'disabled',$4)`,
					serverID, dt.TemplateID, jobName, mustJSON(map[string]any{"template": dt.TemplateName})); err != nil {
					return err
				}
				continue
			}
		}
		// Compare key spec fields that exist on both sides.
		actualSpec, _ := actual["spec"].(map[string]any)
		if actualSpec == nil {
			actualSpec = actual
		}
		diffs := jobSpecDiffs(dt.Spec, actualSpec)
		if len(diffs) > 0 {
			if _, err := tx.Exec(ctx, `INSERT INTO job_drift(server_id, template_id, job_name, kind, detail) VALUES ($1,$2,$3,'spec_mismatch',$4)`,
				serverID, dt.TemplateID, jobName, mustJSON(map[string]any{"diffs": diffs, "template": dt.TemplateName})); err != nil {
				return err
			}
		}
	}
	// Extra jobs: jobs reported by the server not covered by any desired template.
	for name, j := range actualByName {
		if desiredNames[name] {
			continue
		}
		if src, _ := j["source"].(string); src == "fake" {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO job_drift(server_id, job_name, kind, detail) VALUES ($1,$2,'extra',$3)`,
			serverID, name, mustJSON(map[string]any{"note": "job is not covered by any assignment"})); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return nil
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "1" || s == "true" || s == "yes" || s == "on" || s == "active" || s == "enabled"
	}
	return false
}

func contains(list []string, item string) bool {
	for _, v := range list {
		if v == item {
			return true
		}
	}
	return false
}

// ComputeAlerts derives current alerts from stored state without needing the
// agent to be online (heartbeat is checked against last_seen_at).
func (st *Store) ComputeAlerts(ctx context.Context, cfg AlertConfig) ([]Alert, error) {
	servers, err := st.ListServers(ctx, "")
	if err != nil {
		return nil, err
	}
	drifts, err := st.ListDrift(ctx)
	if err != nil {
		return nil, err
	}
	return st.computeAlertsFrom(ctx, cfg, servers, drifts)
}

// computeAlertsFrom derives alerts from already-loaded serves and drift rows
// (used by the overview handler so one request does not re-query the same
// tables twice).
func (st *Store) computeAlertsFrom(ctx context.Context, cfg AlertConfig, servers []Server, drifts []Drift) ([]Alert, error) {
	now := time.Now().UTC()
	var alerts []Alert
	driftByServer := map[string]int{}
	for _, d := range drifts {
		driftByServer[d.ServerID]++
	}

	for _, s := range servers {
		if s.Status == "disabled" {
			continue
		}
		if s.LastSeenAt == nil {
			alerts = append(alerts, Alert{Level: "warn", Kind: "never_seen", ServerID: s.ID, Server: s.Name, Message: "agent has never reported"})
		} else if now.Sub(*s.LastSeenAt) > cfg.HeartbeatAfter {
			alerts = append(alerts, Alert{
				Level: "error", Kind: "heartbeat", ServerID: s.ID, Server: s.Name,
				Message: fmt.Sprintf("agent silent for %s", durationShort(now.Sub(*s.LastSeenAt))),
				Since:   s.LastSeenAt.Format(time.RFC3339),
			})
		}
		// Backup freshness is checked per-job in computeFreshness.
		for _, d := range drifts {
			if d.ServerID != s.ID {
				continue
			}
			level := "warn"
			if d.Kind == "missing" || d.Kind == "disabled" {
				level = "error"
			}
			alerts = append(alerts, Alert{
				Level: level, Kind: "drift:" + d.Kind, ServerID: s.ID, Server: s.Name,
				Message: fmt.Sprintf("job %q: %s", d.JobName, d.Kind),
			})
		}
		// Disk usage alerts.
		for _, d := range s.Disk {
			total, _ := d["total_bytes"].(float64)
			free, _ := d["free_bytes"].(float64)
			path, _ := d["path"].(string)
			if total > 0 && free/total*100 < cfg.DiskFreePercent {
				alerts = append(alerts, Alert{
					Level: "error", Kind: "disk", ServerID: s.ID, Server: s.Name,
					Message: fmt.Sprintf("disk %s free %.1f%%", path, free/total*100),
				})
			}
		}
		if len(s.Errors) > 0 {
			alerts = append(alerts, Alert{
				Level: "warn", Kind: "log_error", ServerID: s.ID, Server: s.Name,
				Message: fmt.Sprintf("%d recent error log line(s)", len(s.Errors)),
			})
		}
		if s.Restic != nil {
			if ok, _ := s.Restic["ok"].(bool); !ok {
				alerts = append(alerts, Alert{Level: "error", Kind: "restic", ServerID: s.ID, Server: s.Name, Message: "restic check failed"})
			}
		}
	}

	// Backup freshness per job template is computed from the runs table.
	freshAlerts, err := st.freshnessAlerts(ctx, cfg, servers)
	if err != nil {
		return nil, err
	}
	alerts = append(alerts, freshAlerts...)
	return alerts, nil
}

func (st *Store) freshnessAlerts(ctx context.Context, cfg AlertConfig, servers []Server) ([]Alert, error) {
	now := time.Now().UTC()
	var alerts []Alert
	rows, err := st.pool.Query(ctx, `
		SELECT server_id::text, MAX(COALESCE(started_at, created_at))
		FROM runs
		WHERE kind IN ('backup','backup_now') AND lower(status) IN ('completed','success','ok')
		GROUP BY server_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lastOKByServer := map[string]*time.Time{}
	for rows.Next() {
		var id string
		var last *time.Time
		if err := rows.Scan(&id, &last); err != nil {
			return nil, err
		}
		lastOKByServer[id] = last
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, s := range servers {
		if s.Status == "disabled" || s.LastSeenAt == nil {
			continue
		}
		lastOK := lastOKByServer[s.ID]
		if lastOK == nil || now.Sub(*lastOK) > cfg.BackupFreshAfter {
			msg := "no successful backup recorded"
			if lastOK != nil {
				msg = fmt.Sprintf("last successful backup %s ago", durationShort(now.Sub(*lastOK)))
			}
			alerts = append(alerts, Alert{Level: "warn", Kind: "freshness", ServerID: s.ID, Server: s.Name, Message: msg})
		}
	}
	return alerts, nil
}

func durationShort(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}
