package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// sanitizeSettings bounds the settings map reported by the agent (allowlisted
// keys are enforced in the adapter too, but never trust agent input).
func sanitizeSettings(in map[string]any) map[string]any {
	out := map[string]any{}
	n := 0
	for k, v := range in {
		if k == "" || len(k) > 64 || n >= 40 {
			continue
		}
		switch x := v.(type) {
		case string:
			out[k] = truncate(sanitizeStr(x, 300), 300)
		case float64, bool, nil:
			out[k] = x
		default:
			continue
		}
		n++
	}
	return out
}

// IngestReport stores the actual state reported by an agent, updates inventory,
// upserts observed backup runs, and recomputes drift for that server.
func (st *Store) IngestReport(ctx context.Context, serverID, agentVersion string, rep proto.Report) error {
	invJSON, _ := json.Marshal(rep.Inventory)
	diskJSON, _ := json.Marshal(rep.Disk)
	jobsJSON, _ := json.Marshal(rep.Jobs)
	errsJSON, _ := json.Marshal(rep.Errors)
	warnsJSON, _ := json.Marshal(rep.Warnings)
	accountsJSON, _ := json.Marshal(rep.Accounts)
	destinationsJSON, _ := json.Marshal(rep.Destinations)
	restorePointsJSON, _ := json.Marshal(rep.RestorePoints)
	settingsJSON, _ := json.Marshal(sanitizeSettings(rep.Settings))
	if rep.Tasks == nil {
		rep.Tasks = []proto.Task{}
	}
	tasksJSON, _ := json.Marshal(rep.Tasks)
	if rep.Logs == nil {
		rep.Logs = []proto.LogFile{}
	}
	logsJSON, _ := json.Marshal(rep.Logs)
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
	if rep.Accounts == nil {
		accountsJSON = []byte("[]")
	}
	if rep.Destinations == nil {
		destinationsJSON = []byte("[]")
	}
	if rep.RestorePoints == nil {
		restorePointsJSON = []byte("[]")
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
			accounts = $25,
			destinations = $26,
			restore_points = $27,
			settings = $28,
			tasks = $29,
			tasks_total = $30,
			logs = $31,
			updated_at = now()
		WHERE id = $1`,
		serverID, rep.Inventory.Hostname, now, agentVersion, rep.Adapter.Version, rep.Adapter.Mode,
		stringArray(rep.Capabilities), invJSON,
		rep.Inventory.BackuplyVersion, rep.Inventory.Panel, rep.Inventory.PanelVersion, rep.Inventory.OS,
		rep.Inventory.License.Type, rep.Inventory.License.Status, rep.Inventory.License.LicensedTo, rep.Inventory.License.ValidTill,
		rep.Inventory.BackupDataPath, diskJSON, jobsJSON, rep.BackupStatusRaw, rep.TaskDBRaw,
		resticJSON, errsJSON, warnsJSON, accountsJSON, destinationsJSON, restorePointsJSON, settingsJSON,
		tasksJSON, rep.TasksTotal, logsJSON,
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

	// Backup freshness, failed backups and missed schedules are derived from
	// the runs table and the jobs reported by agents.
	lastOK, err := st.lastSuccessByServer(ctx)
	if err != nil {
		return nil, err
	}
	alerts = append(alerts, freshnessAlerts(cfg, servers, lastOK, now)...)
	alerts = append(alerts, missedScheduleAlerts(cfg, servers, lastOK, now)...)
	failedAlerts, err := st.failedBackupAlerts(ctx, cfg, servers, lastOK, now)
	if err != nil {
		return nil, err
	}
	alerts = append(alerts, failedAlerts...)

	// Open service/server incidents (Goal 3) share the alert channels.
	if inc, ierr := st.openIncidentAlerts(ctx); ierr == nil {
		alerts = append(alerts, inc...)
	} else {
		log.Printf("[hub] incident alerts: %v", ierr)
	}

	// Monitoring threshold alerts (Goal 2) from metric samples / specs.
	if mon, merr := st.computeMonitorAlerts(ctx, servers, now); merr == nil {
		alerts = append(alerts, mon...)
	} else {
		log.Printf("[hub] monitor alerts: %v", merr)
	}
	return alerts, nil
}

// lastSuccessByServer returns the newest successful backup run per server.
func (st *Store) lastSuccessByServer(ctx context.Context) (map[string]*time.Time, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT server_id::text, MAX(COALESCE(started_at, created_at))
		FROM runs
		WHERE kind IN ('backup','backup_now') AND lower(status) IN ('completed','success','ok')
		GROUP BY server_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lastOK := map[string]*time.Time{}
	for rows.Next() {
		var id string
		var at *time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		lastOK[id] = at
	}
	return lastOK, rows.Err()
}

func freshnessAlerts(cfg AlertConfig, servers []Server, lastOKByServer map[string]*time.Time, now time.Time) []Alert {
	var alerts []Alert
	for _, s := range servers {
		if s.Status == "disabled" || s.LastSeenAt == nil {
			continue
		}
		lastOK := lastOKByServer[s.ID]
		if lastOK == nil || now.Sub(*lastOK) > cfg.BackupFreshAfter {
			msg := "no successful backup recorded"
			since := ""
			if lastOK != nil {
				msg = fmt.Sprintf("last successful backup %s ago", durationShort(now.Sub(*lastOK)))
				since = lastOK.UTC().Format(time.RFC3339)
			}
			alerts = append(alerts, Alert{Level: "warn", Kind: "freshness", ServerID: s.ID, Server: s.Name, Message: msg, Since: since})
		}
	}
	return alerts
}

// failedRun is the newest failed backup run per server.
type failedRun struct {
	User    string
	Job     string
	Message string
	At      time.Time
}

// failedBackupAlerts raises one alert per server whose newest backup run is a
// failure within cfg.FailedWindow. A later successful backup clears it.
func (st *Store) failedBackupAlerts(ctx context.Context, cfg AlertConfig, servers []Server, lastOK map[string]*time.Time, now time.Time) ([]Alert, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT DISTINCT ON (server_id) server_id::text, COALESCE(user_name,''), COALESCE(job_name,''), COALESCE(message,''), COALESCE(started_at, created_at)
		FROM runs
		WHERE kind IN ('backup','backup_now') AND lower(status) IN ('failed','error')
		ORDER BY server_id, COALESCE(started_at, created_at) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	failed := map[string]failedRun{}
	for rows.Next() {
		var id string
		var f failedRun
		if err := rows.Scan(&id, &f.User, &f.Job, &f.Message, &f.At); err != nil {
			return nil, err
		}
		failed[id] = f
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return failedAlertsFrom(cfg, servers, lastOK, failed, now), nil
}

// failedAlertsFrom builds failed_backup alerts from the newest failure per
// server (separated for tests).
func failedAlertsFrom(cfg AlertConfig, servers []Server, lastOK map[string]*time.Time, failed map[string]failedRun, now time.Time) []Alert {
	var alerts []Alert
	for _, s := range servers {
		if s.Status == "disabled" {
			continue
		}
		f, ok := failed[s.ID]
		if !ok {
			continue
		}
		if now.Sub(f.At) > cfg.FailedWindow {
			continue
		}
		if okAt := lastOK[s.ID]; okAt != nil && !f.At.After(*okAt) {
			continue
		}
		who := f.User
		if who == "" {
			who = f.Job
		}
		if who == "" {
			who = "unknown"
		}
		msg := fmt.Sprintf("last backup failed (%s, %s ago)", who, durationShort(now.Sub(f.At)))
		if line := strings.TrimSpace(strings.SplitN(f.Message, "\n", 2)[0]); line != "" {
			if len(line) > 120 {
				line = line[:120] + "…"
			}
			msg += ": " + line
		}
		alerts = append(alerts, Alert{
			Level: "error", Kind: "failed_backup", ServerID: s.ID, Server: s.Name,
			Message: msg, Since: f.At.UTC().Format(time.RFC3339),
		})
	}
	return alerts
}

// missedScheduleAlerts flags enabled jobs whose most recent cron fire time has
// no successful backup at or after it once cfg.MissedGrace has elapsed.
func missedScheduleAlerts(cfg AlertConfig, servers []Server, lastOK map[string]*time.Time, now time.Time) []Alert {
	var alerts []Alert
	for _, s := range servers {
		if s.Status == "disabled" || s.LastSeenAt == nil {
			continue
		}
		loc := time.FixedZone("client", inventoryUTCOffset(s.Inventory)*60)
		last := lastOK[s.ID]
		for _, j := range s.Jobs {
			name, _ := j["name"].(string)
			if name == "" {
				continue
			}
			if e, ok := j["enabled"].(bool); ok && !e {
				continue
			}
			spec, _ := j["spec"].(map[string]any)
			if spec == nil {
				continue
			}
			expr, _ := spec["cron"].(string)
			expr = strings.TrimSpace(expr)
			if expr == "" {
				continue
			}
			// Evaluate the latest fire time that is already older than the
			// grace period: if no successful backup happened since then, the
			// schedule was missed.
			prev, ok := prevCronFire(expr, now.Add(-cfg.MissedGrace).In(loc))
			if !ok {
				continue
			}
			if last != nil && !last.Before(prev.Add(-time.Minute)) {
				continue
			}
			alerts = append(alerts, Alert{
				Level: "error", Kind: "missed_schedule", ServerID: s.ID, Server: s.Name,
				Message: fmt.Sprintf("job %q missed its %s run (cron %q)", name, prev.Format("15:04"), expr),
				Since:   prev.UTC().Format(time.RFC3339),
			})
		}
	}
	return alerts
}

func inventoryUTCOffset(inv map[string]any) int {
	if inv == nil {
		return 0
	}
	switch v := inv["utc_offset_minutes"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	}
	return 0
}

// cronValues expands one cron field ("*", "5", "1,3", "0-30/5") into sorted values.
func cronValues(field string, min, max int) ([]int, bool) {
	seen := map[int]bool{}
	for _, part := range strings.Split(strings.TrimSpace(field), ",") {
		if part == "" {
			return nil, false
		}
		step := 1
		body := part
		if i := strings.Index(part, "/"); i >= 0 {
			body = part[:i]
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return nil, false
			}
			step = n
		}
		var lo, hi int
		switch {
		case body == "*" || body == "":
			lo, hi = min, max
		case strings.Contains(body, "-"):
			segs := strings.SplitN(body, "-", 2)
			a, e1 := strconv.Atoi(segs[0])
			b, e2 := strconv.Atoi(segs[1])
			if e1 != nil || e2 != nil {
				return nil, false
			}
			lo, hi = a, b
		default:
			v, err := strconv.Atoi(body)
			if err != nil {
				return nil, false
			}
			if step == 1 {
				lo, hi = v, v
			} else {
				lo, hi = v, max
			}
		}
		if lo < min || hi > max || lo > hi {
			return nil, false
		}
		for v := lo; v <= hi; v += step {
			seen[v] = true
		}
	}
	if len(seen) == 0 {
		return nil, false
	}
	out := make([]int, 0, len(seen))
	for v := range seen {
		out = append(out, v)
	}
	sort.Ints(out)
	return out, true
}

// prevCronFire returns the latest minute at or before now that matches a
// standard five-field cron expression (minute hour day-of-month month weekday),
// evaluated in now's location.
func prevCronFire(expr string, now time.Time) (time.Time, bool) {
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return time.Time{}, false
	}
	mins, ok1 := cronValues(fields[0], 0, 59)
	hours, ok2 := cronValues(fields[1], 0, 23)
	doms, ok3 := cronValues(fields[2], 1, 31)
	months, ok4 := cronValues(fields[3], 1, 12)
	dowVals, ok5 := cronValues(fields[4], 0, 7)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 {
		return time.Time{}, false
	}
	set := func(vs []int) map[int]bool {
		m := make(map[int]bool, len(vs))
		for _, v := range vs {
			m[v] = true
		}
		return m
	}
	mm, hh, dd, mo, ww := set(mins), set(hours), set(doms), set(months), set(dowVals)
	if ww[7] {
		ww[0] = true
	}
	domWild := strings.TrimSpace(fields[2]) == "*"
	dowWild := strings.TrimSpace(fields[4]) == "*"
	t := now.Truncate(time.Minute)
	limit := t.AddDate(-5, 0, 0)
	for t.After(limit) {
		if !mo[int(t.Month())] {
			t = time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()).Add(-time.Minute)
			continue
		}
		if !(domWild && dowWild) {
			dayOK := true
			switch {
			case domWild:
				dayOK = ww[int(t.Weekday())]
			case dowWild:
				dayOK = dd[t.Day()]
			default:
				dayOK = dd[t.Day()] || ww[int(t.Weekday())]
			}
			if !dayOK {
				t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location()).Add(-time.Minute)
				continue
			}
		}
		if !hh[t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location()).Add(-time.Minute)
			continue
		}
		if !mm[t.Minute()] {
			t = t.Add(-time.Minute)
			continue
		}
		return t, true
	}
	return time.Time{}, false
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
