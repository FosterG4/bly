package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Incident is a persisted problem: one row per problem, kept as history after
// it resolves (SERVICE_HEALTH_SPEC §3).
type Incident struct {
	ID             string           `json:"id"`
	ServerID       string           `json:"server_id"`
	Server         string           `json:"server,omitempty"`
	Kind           string           `json:"kind"` // service_down | agent_offline | server_down | stuck_task | flapping
	Service        string           `json:"service,omitempty"`
	Severity       string           `json:"severity"`
	State          string           `json:"state"` // open | acknowledged | resolved
	Reason         string           `json:"reason"`
	StartedAt      time.Time        `json:"started_at"`
	EndedAt        *time.Time       `json:"ended_at,omitempty"`
	AcknowledgedAt *time.Time       `json:"acknowledged_at,omitempty"`
	AcknowledgedBy string           `json:"acknowledged_by,omitempty"`
	Notes          string           `json:"notes,omitempty"`
	Actions        []map[string]any `json:"actions"`
	LogTail        string           `json:"log_tail,omitempty"`
	DurationSec    *int64           `json:"duration_sec,omitempty"`
}

var watchServiceRe = regexp.MustCompile(`^[a-z0-9][a-z0-9@._-]{0,63}$`)

// startIncidentLoop evaluates service and server reachability every 10 s.
func startIncidentLoop(ctx context.Context, pool *pgxpool.Pool, heartbeatAfter, stuckAfter time.Duration, probePort int) {
	go func() {
		eval := func() {
			if err := evaluateIncidents(ctx, pool, heartbeatAfter, stuckAfter, probePort, time.Now().UTC()); err != nil {
				log.Printf("[incidents] %v", err)
			}
		}
		eval()
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				eval()
			}
		}
	}()
}

type incidentServer struct {
	id, name, host, status string
	seen                   *time.Time
	tasks                  []map[string]any
}

// serviceCheckInterval throttles per-service checks to the spec's ~30 s
// cadence using the sample time (agent refreshes services every 30 s; samples
// arrive every 10 s, so a new sample state opens/closes incidents within a
// minute).
const serviceCheckInterval = 10 * time.Second

func evaluateIncidents(ctx context.Context, pool *pgxpool.Pool, heartbeatAfter, stuckAfter time.Duration, probePort int, now time.Time) error {
	srows, err := pool.Query(ctx, `SELECT id::text, name, COALESCE(hostname,''), status, last_seen_at, tasks FROM servers WHERE status <> 'disabled'`)
	if err != nil {
		return err
	}
	var servers []incidentServer
	for srows.Next() {
		var s incidentServer
		var tasksRaw []byte
		if err := srows.Scan(&s.id, &s.name, &s.host, &s.status, &s.seen, &tasksRaw); err != nil {
			srows.Close()
			return err
		}
		if len(tasksRaw) > 0 {
			_ = json.Unmarshal(tasksRaw, &s.tasks)
		}
		servers = append(servers, s)
	}
	srows.Close()
	if srows.Err() != nil {
		return srows.Err()
	}

	// Latest raw sample per server (fresh within 2 minutes).
	type latest struct {
		at time.Time
		ms proto.MetricSample
		ok bool
	}
	latestBy := map[string]latest{}
	mrows, err := pool.Query(ctx, `
		SELECT DISTINCT ON (server_id) server_id::text, at, data
		FROM metric_samples WHERE at > $1
		ORDER BY server_id, at DESC`, now.Add(-2*time.Minute))
	if err != nil {
		return err
	}
	for mrows.Next() {
		var id string
		var at time.Time
		var data []byte
		if err := mrows.Scan(&id, &at, &data); err != nil {
			mrows.Close()
			return err
		}
		var ms proto.MetricSample
		if json.Unmarshal(data, &ms) == nil {
			latestBy[id] = latest{at: at.UTC(), ms: ms, ok: true}
		}
	}
	mrows.Close()
	if mrows.Err() != nil {
		return mrows.Err()
	}

	for _, s := range servers {
		ls := latestBy[s.id]
		offline := s.seen == nil || now.Sub(*s.seen) > heartbeatAfter
		if offline {
			// One server-level incident instead of one per service. Probe TCP 22
			// to distinguish a likely server outage from a stopped agent; if the
			// probe is blocked/unreachable we say so rather than claiming a
			// confirmed server failure.
			kind, sev, reason := "agent_offline", "warn", ""
			probe := "no hostname configured to probe"
			if probePort <= 0 {
				probe = "reachability probe disabled"
			} else if s.host != "" {
				portStr := strconv.Itoa(probePort)
				conn, derr := net.DialTimeout("tcp", net.JoinHostPort(s.host, portStr), 2*time.Second)
				if derr == nil {
					_ = conn.Close()
					probe = "TCP port " + portStr + " reachable"
				} else {
					kind, sev = "server_down", "error"
					probe = "TCP port " + portStr + " unreachable (server down or firewall blocks the probe)"
				}
			}
			silent := "agent has never reported"
			if s.seen != nil {
				silent = fmt.Sprintf("agent silent for %s", durationShort(now.Sub(*s.seen)))
			}
			if kind == "server_down" {
				reason = fmt.Sprintf("%s and %s — not confirmed: ping/probe may be blocked", silent, probe)
			} else {
				reason = fmt.Sprintf("%s while %s — agent stopped or blocked, server itself not reported down", silent, probe)
			}
			other := "agent_offline"
			if kind == "agent_offline" {
				other = "server_down"
			}
			_ = closeIncidentKind(ctx, pool, s.id, other, "", now)
			if err := ensureIncident(ctx, pool, s.id, kind, "", sev, reason, now); err != nil {
				return err
			}
			// Services become unknown while the agent is offline and per-service
			// incidents are closed so a powered-off server sends one alert.
			_ = closeAllServiceIncidents(ctx, pool, s.id, now)
			_, _ = pool.Exec(ctx, `UPDATE service_state SET state='unknown', consecutive_fail=0, consecutive_ok=0, updated_at=now() WHERE server_id=$1`, s.id)
			continue
		}
		// Server reporting again: close server-level incidents.
		_ = closeIncidentKind(ctx, pool, s.id, "agent_offline", "", now)
		_ = closeIncidentKind(ctx, pool, s.id, "server_down", "", now)

		if !ls.ok || now.Sub(ls.at) > 2*time.Minute {
			continue
		}
		if err := ensureDefaultWatch(ctx, pool, s.id, ls.ms.Services); err != nil {
			return err
		}
		if err := checkServices(ctx, pool, s.id, ls.at, ls.ms.Services, now); err != nil {
			return err
		}
		if err := checkStuckTasks(ctx, pool, s.id, s.tasks, stuckAfter, now); err != nil {
			return err
		}
	}
	return nil
}

// runningTaskProgress extracts in-progress Backuply tasks (actid -> progress %,
// action). A task is running when it has no end time, an explicit failure/
// success status is absent, its text is not Completed/Failed/Success/Cancelled
// and progress < 100.
func runningTaskProgress(tasks []map[string]any) map[string]struct {
	progress int
	action   string
} {
	out := map[string]struct {
		progress int
		action   string
	}{}
	for _, t := range tasks {
		str := func(k string) string {
			if v, ok := t[k]; ok && v != nil {
				return strings.TrimSpace(fmt.Sprint(v))
			}
			return ""
		}
		actid := str("actid")
		if actid == "" {
			continue
		}
		if str("ended") != "" {
			continue
		}
		st := str("status")
		if st == "-1" || st == "1" {
			continue
		}
		txt := strings.ToLower(str("status_txt"))
		if strings.Contains(txt, "complete") || strings.Contains(txt, "failed") || strings.Contains(txt, "success") || strings.Contains(txt, "cancel") {
			continue
		}
		progStr := strings.TrimSuffix(str("progress"), "%")
		prog, err := strconv.Atoi(progStr)
		if err != nil {
			prog = 0
		}
		if prog >= 100 {
			continue
		}
		action := str("action_txt")
		if action == "" {
			action = str("action")
		}
		out[actid] = struct {
			progress int
			action   string
		}{progress: prog, action: action}
	}
	return out
}

// checkStuckTasks tracks task progress changes and opens a stuck_task incident
// when progress has not changed for stuckAfter (default 30 minutes).
func checkStuckTasks(ctx context.Context, pool *pgxpool.Pool, serverID string, tasks []map[string]any, stuckAfter time.Duration, now time.Time) error {
	running := runningTaskProgress(tasks)
	type prow struct {
		progress   int
		action     string
		lastChange time.Time
	}
	existing := map[string]prow{}
	rows, err := pool.Query(ctx, `SELECT actid, progress, action, last_change_at FROM task_progress WHERE server_id=$1`, serverID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, action string
		var pr prow
		if err := rows.Scan(&id, &pr.progress, &pr.action, &pr.lastChange); err != nil {
			rows.Close()
			return err
		}
		pr.action = action
		existing[id] = pr
	}
	rows.Close()
	for actid, cur := range running {
		prev, seen := existing[actid]
		if !seen || prev.progress != cur.progress {
			if _, err := pool.Exec(ctx, `
				INSERT INTO task_progress(server_id, actid, progress, action, first_seen_at, last_change_at)
				VALUES ($1,$2,$3,$4,$5,$5)
				ON CONFLICT (server_id, actid) DO UPDATE SET progress=EXCLUDED.progress, action=EXCLUDED.action, last_change_at=$5`,
				serverID, actid, cur.progress, cur.action, now); err != nil {
				return err
			}
			_ = closeIncidentKind(ctx, pool, serverID, "stuck_task", actid, now)
			continue
		}
		if now.Sub(prev.lastChange) >= stuckAfter {
			reason := fmt.Sprintf("Backuply task %s (%s) stuck at %d%% — no progress change for %s (limit %s)",
				actid, orNone(cur.action), cur.progress, durationShort(now.Sub(prev.lastChange)), durationShort(stuckAfter))
			if err := ensureIncident(ctx, pool, serverID, "stuck_task", actid, "error", reason, now); err != nil {
				return err
			}
		}
	}
	for actid := range existing {
		if _, ok := running[actid]; !ok {
			_ = closeIncidentKind(ctx, pool, serverID, "stuck_task", actid, now)
			_, _ = pool.Exec(ctx, `DELETE FROM task_progress WHERE server_id=$1 AND actid=$2`, serverID, actid)
		}
	}
	return nil
}

// ensureDefaultWatch suggests a starting watch list once per server: the
// services that are active, skipping systemd alias duplicates.
func ensureDefaultWatch(ctx context.Context, pool *pgxpool.Pool, serverID string, states []proto.ServiceState) error {
	if len(states) == 0 {
		return nil
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM service_watch_init WHERE server_id=$1)`, serverID).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	active := map[string]bool{}
	for _, st := range states {
		if st.Active {
			active[st.Name] = true
		}
	}
	skip := map[string]string{"mariadb": "mysqld", "apache2": "httpd", "cron": "crond"}
	for _, st := range states {
		if !st.Active {
			continue
		}
		if alias, ok := skip[st.Name]; ok && active[alias] {
			continue
		}
		if _, err := pool.Exec(ctx, `INSERT INTO service_watch(server_id, service) VALUES ($1,$2) ON CONFLICT DO NOTHING`, serverID, st.Name); err != nil {
			return err
		}
	}
	_, err := pool.Exec(ctx, `INSERT INTO service_watch_init(server_id) VALUES ($1) ON CONFLICT DO NOTHING`, serverID)
	return err
}

type svcRow struct {
	fail, ok  int
	restarts  int
	lastCheck time.Time
	state     string
	window    []time.Time
}

// checkServices advances the 2-fail / 2-ok state machine for watched services.
func checkServices(ctx context.Context, pool *pgxpool.Pool, serverID string, sampleAt time.Time, states []proto.ServiceState, now time.Time) error {
	wrow, err := pool.Query(ctx, `SELECT service, auto_restart FROM service_watch WHERE server_id=$1`, serverID)
	if err != nil {
		return err
	}
	var watched []string
	autoRestart := map[string]bool{}
	for wrow.Next() {
		var svc string
		var ar bool
		if err := wrow.Scan(&svc, &ar); err != nil {
			wrow.Close()
			return err
		}
		watched = append(watched, svc)
		autoRestart[svc] = ar
	}
	wrow.Close()
	if len(watched) == 0 {
		return nil
	}
	cur := map[string]svcRow{}
	srows, err := pool.Query(ctx, `SELECT service, consecutive_fail, consecutive_ok, restarts, COALESCE(last_checked_at, to_timestamp(0)), state, restarts_window FROM service_state WHERE server_id=$1`, serverID)
	if err != nil {
		return err
	}
	for srows.Next() {
		var svc string
		var r svcRow
		if err := srows.Scan(&svc, &r.fail, &r.ok, &r.restarts, &r.lastCheck, &r.state, &r.window); err != nil {
			srows.Close()
			return err
		}
		cur[svc] = r
	}
	srows.Close()
	byName := map[string]proto.ServiceState{}
	for _, st := range states {
		byName[st.Name] = st
	}
	for _, svc := range watched {
		st, present := byName[svc]
		r := cur[svc]
		if !present {
			_, _ = pool.Exec(ctx, `UPDATE service_state SET state='unknown', updated_at=now() WHERE server_id=$1 AND service=$2`, serverID, svc)
			continue
		}
		if !r.lastCheck.IsZero() && sampleAt.Sub(r.lastCheck) < serviceCheckInterval {
			continue // already counted this sample state
		}
		r.lastCheck = sampleAt
		// A watched service that comes back after being down counts as a
		// restart; 3 restarts in 10 minutes = flapping (its own incident).
		wasDown := r.fail > 0 || r.state == "down"
		r.window = pruneRestartWindow(r.window, sampleAt)
		if st.Active && wasDown {
			r.window = append(r.window, sampleAt.UTC())
		}
		if st.Active {
			r.ok++
			r.fail = 0
		} else {
			r.fail++
			r.ok = 0
		}
		state := "ok"
		if r.fail > 0 {
			state = "down"
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO service_state(server_id, service, state, consecutive_fail, consecutive_ok, restarts, last_status, last_checked_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,now())
			ON CONFLICT (server_id, service) DO UPDATE SET
				state=EXCLUDED.state, consecutive_fail=EXCLUDED.consecutive_fail, consecutive_ok=EXCLUDED.consecutive_ok,
				restarts=EXCLUDED.restarts, last_status=EXCLUDED.last_status, last_checked_at=EXCLUDED.last_checked_at, updated_at=now()`,
			serverID, svc, state, r.fail, r.ok, st.Restarts, st.Status+" "+st.SubState, sampleAt); err != nil {
			return err
		}
		if _, err := pool.Exec(ctx, `UPDATE service_state SET restarts_window=$3 WHERE server_id=$1 AND service=$2`, serverID, svc, r.window); err != nil {
			return err
		}
		if len(r.window) >= 3 {
			reason := fmt.Sprintf("service %s restarted %d times in 10 minutes (flapping)", svc, len(r.window))
			if err := ensureIncident(ctx, pool, serverID, "flapping", svc, "warn", reason, now); err != nil {
				return err
			}
		} else {
			if err := closeIncidentKind(ctx, pool, serverID, "flapping", svc, now); err != nil {
				return err
			}
		}
		if r.fail >= 2 {
			reason := fmt.Sprintf("service %s is %s (%s) — %d failed checks", svc, st.Status, orNone(st.SubState), r.fail)
			if err := ensureIncident(ctx, pool, serverID, "service_down", svc, "error", reason, now); err != nil {
				return err
			}
			if err := maybeAutoRestart(ctx, pool, serverID, svc, autoRestart[svc], now); err != nil {
				return err
			}
		}
		if r.ok >= 2 {
			if err := closeIncidentKind(ctx, pool, serverID, "service_down", svc, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// pruneRestartWindow drops restart events older than 10 minutes.
func pruneRestartWindow(events []time.Time, now time.Time) []time.Time {
	cutoff := now.Add(-10 * time.Minute)
	out := events[:0:0]
	for _, t := range events {
		if t.After(cutoff) {
			out = append(out, t)
		}
	}
	return out
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "no sub-state"
	}
	return s
}

func ensureIncident(ctx context.Context, pool *pgxpool.Pool, serverID, kind, service, severity, reason string, now time.Time) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO incidents(server_id, kind, service, severity, state, reason, started_at, updated_at)
		VALUES ($1,$2,$3,$4,'open',$5,$6,now())
		ON CONFLICT (server_id, kind, service) WHERE ended_at IS NULL
		DO UPDATE SET reason=EXCLUDED.reason, severity=EXCLUDED.severity, updated_at=now()`,
		serverID, kind, service, severity, reason, now)
	return err
}

func closeIncidentKind(ctx context.Context, pool *pgxpool.Pool, serverID, kind, service string, now time.Time) error {
	_, err := pool.Exec(ctx, `
		UPDATE incidents SET ended_at=$4, state='resolved', updated_at=now(), reason = CASE WHEN reason = '' THEN 'resolved' ELSE reason END
		WHERE server_id=$1 AND kind=$2 AND service=$3 AND ended_at IS NULL`, serverID, kind, service, now)
	return err
}

func closeAllServiceIncidents(ctx context.Context, pool *pgxpool.Pool, serverID string, now time.Time) error {
	_, err := pool.Exec(ctx, `
		UPDATE incidents SET ended_at=$2, state='resolved', updated_at=now(), reason = reason || ' (closed: server/agent offline)'
		WHERE server_id=$1 AND kind='service_down' AND ended_at IS NULL`, serverID, now)
	return err
}

// openIncidentAlerts exposes open incidents as alerts so they share the
// existing alert channels and open/resolve notification logic.
func (st *Store) openIncidentAlerts(ctx context.Context) ([]Alert, error) {
	rows, err := st.pool.Query(ctx, `
		SELECT i.id::text, i.server_id::text, COALESCE(s.name,''), i.kind, i.service, i.severity, i.reason, i.started_at
		FROM incidents i LEFT JOIN servers s ON s.id = i.server_id
		WHERE i.ended_at IS NULL AND COALESCE(s.status,'') <> 'disabled'
		ORDER BY i.started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Alert
	for rows.Next() {
		var id, sid, sname, kind, service, sev, reason string
		var started time.Time
		if err := rows.Scan(&id, &sid, &sname, &kind, &service, &sev, &reason, &started); err != nil {
			return nil, err
		}
		k := "incident:" + kind
		if service != "" {
			k += ":" + service
		}
		level := "warn"
		if sev == "error" {
			level = "error"
		}
		out = append(out, Alert{
			Level: level, Kind: k, ServerID: sid, Server: sname,
			Message: reason, Since: started.UTC().Format(time.RFC3339),
		})
	}
	return out, rows.Err()
}

// ---------------- API ----------------

func (h *Hub) apiListIncidents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	state := strings.TrimSpace(q.Get("state"))
	if state == "" {
		state = "open"
	}
	sid := strings.TrimSpace(q.Get("server_id"))
	if state != "open" && state != "resolved" && state != "acknowledged" && state != "all" {
		writeAPIError(w, errBadRequest("validation", "state must be open, acknowledged, resolved or all"))
		return
	}
	rows, err := h.store.pool.Query(ctx, `
		SELECT i.id::text, i.server_id::text, COALESCE(s.name,''), i.kind, i.service, i.severity, i.state, i.reason,
		       i.started_at, i.ended_at, i.acknowledged_at, COALESCE(i.acknowledged_by,''), i.notes, i.actions, i.log_tail
		FROM incidents i LEFT JOIN servers s ON s.id = i.server_id
		WHERE ($1 = 'all' OR ($1 = 'open' AND i.ended_at IS NULL) OR ($1 = 'resolved' AND i.ended_at IS NOT NULL) OR ($1 = 'acknowledged' AND i.acknowledged_at IS NOT NULL))
		  AND ($2 = '' OR i.server_id::text = $2)
		ORDER BY (i.ended_at IS NULL) DESC, i.started_at DESC
		LIMIT 200`, state, sid)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := []Incident{}
	for rows.Next() {
		var in Incident
		var actions []byte
		if err := rows.Scan(&in.ID, &in.ServerID, &in.Server, &in.Kind, &in.Service, &in.Severity, &in.State, &in.Reason,
			&in.StartedAt, &in.EndedAt, &in.AcknowledgedAt, &in.AcknowledgedBy, &in.Notes, &actions, &in.LogTail); err != nil {
			writeAPIError(w, err)
			return
		}
		_ = json.Unmarshal(actions, &in.Actions)
		if in.Actions == nil {
			in.Actions = []map[string]any{}
		}
		end := now
		if in.EndedAt != nil {
			end = *in.EndedAt
		}
		d := int64(end.Sub(in.StartedAt).Seconds())
		in.DurationSec = &d
		out = append(out, in)
	}
	writeAPIJSON(w, 200, map[string]any{"incidents": out})
}

func (h *Hub) apiAckIncident(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if u == nil || !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	tag, err := h.store.pool.Exec(ctx, `
		UPDATE incidents SET state='acknowledged', acknowledged_at=COALESCE(acknowledged_at, now()), acknowledged_by=COALESCE(acknowledged_by,$2), updated_at=now()
		WHERE id=$1 AND ended_at IS NULL`, id, u.Username)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(w, apiNotFound("open incident not found"))
		return
	}
	h.svcAudit(ctx, u, "incident_ack", "incident", id, nil)
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiServerServices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := h.store.GetServer(ctx, id); err != nil {
		writeAPIError(w, err)
		return
	}
	var data []byte
	services := []proto.ServiceState{}
	if err := h.store.pool.QueryRow(ctx, `SELECT data FROM metric_samples WHERE server_id=$1 ORDER BY at DESC LIMIT 1`, id).Scan(&data); err == nil {
		var ms proto.MetricSample
		if json.Unmarshal(data, &ms) == nil && ms.Services != nil {
			services = ms.Services
		}
	}
	type watchedRow struct {
		Service       string     `json:"service"`
		AutoRestart   bool       `json:"auto_restart"`
		State         string     `json:"state"`
		Restarts      int        `json:"restarts"`
		LastStatus    string     `json:"last_status,omitempty"`
		LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
		ActiveSince   string     `json:"active_since,omitempty"`
		ActiveForSec  *int64     `json:"active_for_sec,omitempty"`
	}
	watched := []watchedRow{}
	rows, err := h.store.pool.Query(ctx, `
		SELECT w.service, w.auto_restart, COALESCE(st.state,'unknown'), COALESCE(st.restarts,0), COALESCE(st.last_status,''), st.last_checked_at
		FROM service_watch w LEFT JOIN service_state st ON st.server_id=w.server_id AND st.service=w.service
		WHERE w.server_id=$1 ORDER BY w.service`, id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer rows.Close()
	rand := map[string]proto.ServiceState{}
	for _, s := range services {
		rand[s.Name] = s
	}
	now := time.Now().UTC()
	for rows.Next() {
		var wr watchedRow
		var lastCheck *time.Time
		if err := rows.Scan(&wr.Service, &wr.AutoRestart, &wr.State, &wr.Restarts, &wr.LastStatus, &lastCheck); err != nil {
			writeAPIError(w, err)
			return
		}
		wr.LastCheckedAt = lastCheck
		if ss, ok := rand[wr.Service]; ok {
			wr.ActiveSince = ss.ActiveSince
			if ss.ActiveSince != "" {
				if t, err := time.Parse(time.RFC3339, ss.ActiveSince); err == nil {
					d := int64(now.Sub(t).Seconds())
					if d >= 0 {
						wr.ActiveForSec = &d
					}
				}
			}
		}
		watched = append(watched, wr)
	}
	var initd bool
	_ = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM service_watch_init WHERE server_id=$1)`, id).Scan(&initd)
	writeAPIJSON(w, 200, map[string]any{"detected": services, "watched": watched, "watch_initialized": initd})
}

func (h *Hub) apiPutServiceWatch(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if u == nil || !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := h.store.GetServer(ctx, id); err != nil {
		writeAPIError(w, err)
		return
	}
	var body struct {
		Services    []string `json:"services"`
		AutoRestart []string `json:"auto_restart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, errBadRequest("validation", "invalid JSON body"))
		return
	}
	if len(body.Services) > 64 {
		writeAPIError(w, errBadRequest("validation", "at most 64 watched services"))
		return
	}
	clean := make([]string, 0, len(body.Services))
	seen := map[string]bool{}
	for _, svc := range body.Services {
		svc = strings.TrimSpace(svc)
		if !watchServiceRe.MatchString(svc) {
			writeAPIError(w, errBadRequest("validation", fmt.Sprintf("invalid service name %q", svc)))
			return
		}
		if !seen[svc] {
			seen[svc] = true
			clean = append(clean, svc)
		}
	}
	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM service_watch WHERE server_id=$1 AND NOT (service = ANY($2))`, id, clean); err != nil {
		writeAPIError(w, err)
		return
	}
	autoList := make([]string, 0, len(body.AutoRestart))
	validAuto := map[string]bool{}
	for _, svc := range body.AutoRestart {
		if !seen[svc] {
			writeAPIError(w, errBadRequest("validation", fmt.Sprintf("auto_restart service %q is not in the watched list", svc)))
			return
		}
		validAuto[svc] = true
		autoList = append(autoList, svc)
	}
	for _, svc := range clean {
		ar := validAuto[svc]
		if _, err := tx.Exec(ctx, `INSERT INTO service_watch(server_id, service, auto_restart) VALUES ($1,$2,$3) ON CONFLICT (server_id, service) DO UPDATE SET auto_restart=EXCLUDED.auto_restart`, id, svc, ar); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO service_watch_init(server_id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
		writeAPIError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeAPIError(w, err)
		return
	}
	h.svcAudit(ctx, u, "service_watch_update", "server", id, map[string]any{"services": clean, "auto_restart": autoList})
	writeAPIJSON(w, 200, map[string]any{"ok": true, "services": clean})
}

var errIncidentNotFound = errors.New("incident not found")

// apiIncidentNotes stores operator notes on an incident.
func (h *Hub) apiIncidentNotes(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if u == nil || !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	ctx := r.Context()
	id := r.PathValue("id")
	var body struct {
		Notes string `json:"notes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
		writeAPIError(w, errBadRequest("validation", "invalid JSON body"))
		return
	}
	notes := strings.TrimSpace(body.Notes)
	if len(notes) > 2000 || strings.ContainsRune(notes, 0) {
		writeAPIError(w, errBadRequest("validation", "notes must be text up to 2000 characters"))
		return
	}
	tag, err := h.store.pool.Exec(ctx, `UPDATE incidents SET notes=$2, updated_at=now() WHERE id=$1`, id, notes)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(w, apiNotFound("incident not found"))
		return
	}
	h.svcAudit(ctx, u, "incident_note", "incident", id, map[string]any{"notes": notes})
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// maybeAutoRestart queues a signed restart_service command for a stopped
// watched service when auto-restart is explicitly enabled for it. Off by
// default; at most one attempt per minute and at most 3 in 10 minutes, then
// it stops and the incident reason says so.
func maybeAutoRestart(ctx context.Context, pool *pgxpool.Pool, serverID, svc string, enabled bool, now time.Time) error {
	if !enabled {
		return nil
	}
	var n int
	var ageSec float64
	if err := pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(EXTRACT(EPOCH FROM (now() - max(created_at))), 999)::float8
		FROM commands
		WHERE server_id=$1 AND type='restart_service' AND requested_by='auto-restart'
		  AND args->>'service'=$2 AND created_at > now() - interval '10 minutes'`, serverID, svc).Scan(&n, &ageSec); err != nil {
		return err
	}
	if n >= 3 {
		_, _ = pool.Exec(ctx, `
			UPDATE incidents SET reason = reason || ' — auto-restart stopped after 3 tries in 10 minutes', updated_at=now()
			WHERE server_id=$1 AND kind='service_down' AND service=$2 AND ended_at IS NULL AND reason NOT LIKE '%auto-restart stopped%'`, serverID, svc)
		return nil
	}
	if ageSec < 60 {
		return nil
	}
	args, _ := json.Marshal(map[string]any{"service": svc})
	if _, err := pool.Exec(ctx, `
		INSERT INTO commands(server_id, type, args, status, confirmed, requested_by)
		VALUES ($1,'restart_service',$2::jsonb,'pending',true,'auto-restart')`, serverID, string(args)); err != nil {
		return err
	}
	_, _ = pool.Exec(ctx, `
		UPDATE incidents SET actions = actions || jsonb_build_array(jsonb_build_object('at', $3::text, 'action', 'auto_restart', 'service', $2)), updated_at=now()
		WHERE server_id=$1 AND kind='service_down' AND service=$2 AND ended_at IS NULL`, serverID, svc, now.UTC().Format(time.RFC3339))
	return nil
}
