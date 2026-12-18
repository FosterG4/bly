package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
	"github.com/jackc/pgx/v5/pgtype"
)

// MonitorRules are the editable monitoring alert thresholds (spec defaults).
type MonitorRules struct {
	CPUWarn  float64 `json:"cpu_warn_pct"`
	CPUCrit  float64 `json:"cpu_crit_pct"`
	CPUFor   int     `json:"cpu_for_sec"`
	MemWarn  float64 `json:"mem_warn_pct"`
	MemCrit  float64 `json:"mem_crit_pct"`
	MemFor   int     `json:"mem_for_sec"`
	DiskWarn float64 `json:"disk_warn_pct"`
	DiskCrit float64 `json:"disk_crit_pct"`
	DiskFor  int     `json:"disk_for_sec"`
	IOWarn   float64 `json:"io_warn_pct"`
	IOCrit   float64 `json:"io_crit_pct"`
	IOFor    int     `json:"io_for_sec"`
	LoadWarn float64 `json:"load_warn"`
	LoadCrit float64 `json:"load_crit"`
	LoadFor  int     `json:"load_for_sec"`
}

// defaultMonitorRules returns the SERVER_MONITORING_SPEC §5 defaults.
func defaultMonitorRules() MonitorRules {
	return MonitorRules{
		CPUWarn: 85, CPUCrit: 95, CPUFor: 600,
		MemWarn: 15, MemCrit: 5, MemFor: 300,
		DiskWarn: 85, DiskCrit: 95, DiskFor: 300,
		IOWarn: 85, IOCrit: 95, IOFor: 600,
		LoadWarn: 1.5, LoadCrit: 3, LoadFor: 600,
	}
}

// applyMonitorOverrides overlays a stored settings object on base and
// validates the merged result. Unknown keys are rejected so typos do not
// silently do nothing.
func applyMonitorOverrides(base MonitorRules, raw map[string]any) (MonitorRules, error) {
	allowed := map[string]bool{
		"cpu_warn_pct": true, "cpu_crit_pct": true, "cpu_for_sec": true,
		"mem_warn_pct": true, "mem_crit_pct": true, "mem_for_sec": true,
		"disk_warn_pct": true, "disk_crit_pct": true, "disk_for_sec": true,
		"io_warn_pct": true, "io_crit_pct": true, "io_for_sec": true,
		"load_warn": true, "load_crit": true, "load_for_sec": true,
	}
	r := base
	num := func(k string) (float64, bool, error) {
		v, ok := raw[k]
		if !ok || v == nil {
			return 0, false, nil
		}
		f, ok := v.(float64)
		if !ok {
			f2, ok2 := v.(int)
			if !ok2 {
				return 0, false, fmt.Errorf("%s must be a number", k)
			}
			f = float64(f2)
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false, fmt.Errorf("%s must be a finite number", k)
		}
		return f, true, nil
	}
	sec := func(k string, dst *int) error {
		f, ok, err := num(k)
		if err != nil || !ok {
			return err
		}
		if f < 10 || f > 86400 || f != math.Trunc(f) {
			return fmt.Errorf("%s must be a whole number of seconds between 10 and 86400", k)
		}
		*dst = int(f)
		return nil
	}
	for k := range raw {
		if !allowed[k] {
			return r, fmt.Errorf("unknown setting %q", k)
		}
	}
	pct := func(k string, dst *float64) error {
		f, ok, err := num(k)
		if err != nil || !ok {
			return err
		}
		if f <= 0 || f > 100 {
			return fmt.Errorf("%s must be between 0 and 100", k)
		}
		*dst = f
		return nil
	}
	pos := func(k string, dst *float64) error {
		f, ok, err := num(k)
		if err != nil || !ok {
			return err
		}
		if f <= 0 || f > 1000 {
			return fmt.Errorf("%s must be between 0 and 1000", k)
		}
		*dst = f
		return nil
	}
	for _, err := range []error{
		pct("cpu_warn_pct", &r.CPUWarn), pct("cpu_crit_pct", &r.CPUCrit), sec("cpu_for_sec", &r.CPUFor),
		pct("mem_warn_pct", &r.MemWarn), pct("mem_crit_pct", &r.MemCrit), sec("mem_for_sec", &r.MemFor),
		pct("disk_warn_pct", &r.DiskWarn), pct("disk_crit_pct", &r.DiskCrit), sec("disk_for_sec", &r.DiskFor),
		pct("io_warn_pct", &r.IOWarn), pct("io_crit_pct", &r.IOCrit), sec("io_for_sec", &r.IOFor),
		pos("load_warn", &r.LoadWarn), pos("load_crit", &r.LoadCrit), sec("load_for_sec", &r.LoadFor),
	} {
		if err != nil {
			return r, err
		}
	}
	if r.CPUCrit < r.CPUWarn {
		return r, errors.New("cpu_crit_pct must be >= cpu_warn_pct")
	}
	if r.MemCrit > r.MemWarn {
		return r, errors.New("mem_crit_pct must be <= mem_warn_pct (lower = worse)")
	}
	if r.DiskCrit < r.DiskWarn {
		return r, errors.New("disk_crit_pct must be >= disk_warn_pct")
	}
	if r.IOCrit < r.IOWarn {
		return r, errors.New("io_crit_pct must be >= io_warn_pct")
	}
	if r.LoadCrit < r.LoadWarn {
		return r, errors.New("load_crit must be >= load_warn")
	}
	return r, nil
}

// errServerAlertSettings is returned by validate functions with bad input.
var errServerAlertSettings = errors.New("invalid alert settings")

type monitorPoint struct {
	at            time.Time
	cpu           *float64
	memAvail      *float64
	diskMax       *float64
	ioMax         *float64
	inodeMax      *float64
	loadPerThread *float64
	smartBad      bool
	smartDetail   string
	raidBad       bool
	raidDetail    string
}

// monitorAlertsFromPoints evaluates the monitoring rules on a server's recent
// samples. Pure function so the thresholds and durations are unit tested.
func monitorAlertsFromPoints(serverID, serverName string, rules MonitorRules, points []monitorPoint, now time.Time) []Alert {
	if len(points) == 0 {
		return nil
	}
	sort.Slice(points, func(i, j int) bool { return points[i].at.Before(points[j].at) })
	latest := points[len(points)-1]
	// Only evaluate when the server is still reporting (fresh within 60 s);
	// stale data must not keep firing threshold alerts.
	if now.Sub(latest.at) > 60*time.Second {
		return nil
	}
	var out []Alert

	// sustained reports a breach only when every sample in the window breaks
	// the threshold and the samples cover at least 80% of the required span.
	sustained := func(forSec int, get func(monitorPoint) *float64, breach func(float64) bool) (bool, time.Time, float64) {
		// Anchor the window on the latest sample, not wall-clock now: queries
		// arrive between samples and a now-anchored window would drop the
		// oldest sample and never cover short durations.
		win := latest.at.Add(-time.Duration(forSec) * time.Second)
		var vals []struct {
			at time.Time
			v  float64
		}
		for _, p := range points {
			if p.at.Before(win) {
				continue
			}
			v := get(p)
			if v == nil {
				return false, time.Time{}, 0
			}
			vals = append(vals, struct {
				at time.Time
				v  float64
			}{p.at, *v})
		}
		if len(vals) < 2 {
			return false, time.Time{}, 0
		}
		span := vals[len(vals)-1].at.Sub(vals[0].at)
		if span < time.Duration(float64(forSec)*0.8*float64(time.Second)) {
			return false, time.Time{}, 0 // not enough history yet
		}
		for _, x := range vals {
			if !breach(x.v) {
				return false, time.Time{}, 0
			}
		}
		return true, vals[0].at, vals[len(vals)-1].v
	}

	thresh := func(kind, label, unit string, forSec int, get func(monitorPoint) *float64, warn, crit float64, lowerIsBad bool) {
		var breachWarn, breachCrit func(float64) bool
		if lowerIsBad {
			breachWarn = func(v float64) bool { return v < warn }
			breachCrit = func(v float64) bool { return v < crit }
		} else {
			breachWarn = func(v float64) bool { return v >= warn }
			breachCrit = func(v float64) bool { return v >= crit }
		}
		type check struct {
			level string
			th    float64
			fn    func(float64) bool
			word  string
		}
		checks := []check{
			{"error", crit, breachCrit, "critical"},
			{"warn", warn, breachWarn, "warning"},
		}
		for _, c := range checks {
			if ok, since, val := sustained(forSec, get, c.fn); ok {
				cmp := "≥"
				if lowerIsBad {
					cmp = "<"
				}
				out = append(out, Alert{
					Level: c.level, Kind: kind, ServerID: serverID, Server: serverName,
					Message: fmt.Sprintf("%s %s%.1f%s for %s (%s threshold %s%.1f%s)",
						label, valueWord(cmp), val, unit, durationShort(time.Duration(forSec)*time.Second), c.word, belowWord(cmp), c.th, unit),
					Since: since.UTC().Format(time.RFC3339),
				})
				return
			}
		}
	}

	thresh("monitor_cpu", "CPU usage", "%", rules.CPUFor, func(p monitorPoint) *float64 { return p.cpu }, rules.CPUWarn, rules.CPUCrit, false)
	thresh("monitor_mem", "Available RAM", "%", rules.MemFor, func(p monitorPoint) *float64 { return p.memAvail }, rules.MemWarn, rules.MemCrit, true)
	thresh("monitor_disk", "Disk usage", "%", rules.DiskFor, func(p monitorPoint) *float64 { return p.diskMax }, rules.DiskWarn, rules.DiskCrit, false)
	thresh("monitor_inodes", "Inode usage", "%", rules.DiskFor, func(p monitorPoint) *float64 { return p.inodeMax }, rules.DiskWarn, rules.DiskCrit, false)
	thresh("monitor_io", "Disk busy", "%", rules.IOFor, func(p monitorPoint) *float64 { return p.ioMax }, rules.IOWarn, rules.IOCrit, false)
	thresh("monitor_load", "Load per CPU thread", "", rules.LoadFor, func(p monitorPoint) *float64 { return p.loadPerThread }, rules.LoadWarn, rules.LoadCrit, false)

	// SMART / RAID problems alert at once (no duration).
	if latest.smartBad {
		msg := "SMART health check FAILED"
		if latest.smartDetail != "" {
			msg += ": " + latest.smartDetail
		}
		out = append(out, Alert{Level: "error", Kind: "monitor_smart", ServerID: serverID, Server: serverName, Message: msg, Since: latest.at.UTC().Format(time.RFC3339)})
	}
	if latest.raidBad {
		msg := "RAID array degraded"
		if latest.raidDetail != "" {
			msg += ": " + truncate(strings.ReplaceAll(latest.raidDetail, "\n", " "), 160)
		}
		out = append(out, Alert{Level: "error", Kind: "monitor_raid", ServerID: serverID, Server: serverName, Message: msg, Since: latest.at.UTC().Format(time.RFC3339)})
	}
	return out
}

func valueWord(cmp string) string {
	if cmp == "≥" {
		return "≥"
	}
	return "<"
}

func belowWord(cmp string) string {
	if cmp == "≥" {
		return "≥"
	}
	return "<"
}

// pf converts a nullable SQL double into *float64 (nil = not available).
func pf(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	x := v.Float64
	return &x
}

// globalAlertRules loads the global settings row (empty = defaults) and
// returns the effective base rules plus the raw stored overrides.
func (st *Store) globalAlertRules(ctx context.Context) (MonitorRules, map[string]any, error) {
	rules := defaultMonitorRules()
	stored := map[string]any{}
	var raw []byte
	err := st.pool.QueryRow(ctx, `SELECT settings FROM global_alert_settings WHERE id=1`).Scan(&raw)
	if err != nil && !errorsIsNoRows(err) {
		return rules, stored, err
	}
	if len(raw) > 0 {
		if json.Unmarshal(raw, &stored) == nil {
			if r2, aerr := applyMonitorOverrides(rules, stored); aerr == nil {
				rules = r2
			}
		}
	}
	return rules, stored, nil
}

// errorsIsNoRows keeps this file independent of pgx error imports.
func errorsIsNoRows(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no rows")
}

// computeMonitorAlerts loads recent samples, specs and per-server alert
// settings and derives the monitoring alerts (muted servers are skipped).
func (st *Store) computeMonitorAlerts(ctx context.Context, servers []Server, now time.Time) ([]Alert, error) {
	serverByID := map[string]Server{}
	for _, s := range servers {
		if s.Status != "disabled" {
			serverByID[s.ID] = s
		}
	}
	if len(serverByID) == 0 {
		return nil, nil
	}

	// Global rules are the base; per-server rows override them.
	baseRules, _, berr := st.globalAlertRules(ctx)
	if berr != nil {
		baseRules = defaultMonitorRules()
	}
	// Settings + mute state.
	rows, err := st.pool.Query(ctx, `SELECT server_id::text, settings, muted_until FROM server_alert_settings`)
	if err != nil {
		return nil, err
	}
	rulesByServer := map[string]MonitorRules{}
	muted := map[string]bool{}
	for rows.Next() {
		var id string
		var raw []byte
		var mutedUntil *time.Time
		if err := rows.Scan(&id, &raw, &mutedUntil); err != nil {
			rows.Close()
			return nil, err
		}
		if mutedUntil != nil && mutedUntil.After(now) {
			muted[id] = true
		}
		rules := baseRules
		if len(raw) > 0 {
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil {
				if r2, err := applyMonitorOverrides(rules, m); err == nil {
					rules = r2
				}
			}
		}
		rulesByServer[id] = rules
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	// Threads per server from specs (load per thread needs it).
	threads := map[string]int{}
	srows, err := st.pool.Query(ctx, `SELECT server_id::text, COALESCE((specs->>'threads')::int, 0) FROM server_specs`)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var id string
		var n int
		if err := srows.Scan(&id, &n); err == nil {
			threads[id] = n
		}
	}
	srows.Close()

	// Raw samples from the last 25 minutes (covers the 10-minute windows).
	points := map[string][]monitorPoint{}
	mrows, err := st.pool.Query(ctx, `
		SELECT server_id::text, at, cpu_pct, mem_avail_pct, disk_max_pct, io_busy_pct, data
		FROM metric_samples
		WHERE at >= $1
		ORDER BY server_id, at`, now.Add(-25*time.Minute))
	if err != nil {
		return nil, err
	}
	for mrows.Next() {
		var id string
		var at time.Time
		var cpu, mem, disk, io pgtype.Float8
		var data []byte
		if err := mrows.Scan(&id, &at, &cpu, &mem, &disk, &io, &data); err != nil {
			mrows.Close()
			return nil, err
		}
		if _, ok := serverByID[id]; !ok {
			continue
		}
		p := monitorPoint{
			at: at.UTC(), cpu: pf(cpu), memAvail: pf(mem), diskMax: pf(disk), ioMax: pf(io),
		}
		var ms proto.MetricSample
		if json.Unmarshal(data, &ms) == nil {
			for _, d := range ms.Disks {
				if d.InodesValid {
					v := d.InodesPct
					if p.inodeMax == nil || v > *p.inodeMax {
						p.inodeMax = &v
					}
				}
			}
			if th := threads[id]; th > 0 {
				v := ms.CPU.Load1 / float64(th)
				p.loadPerThread = &v
			}
			if ms.Health != nil {
				for _, sm := range ms.Health.SMART {
					if sm.Passed != nil && !*sm.Passed {
						p.smartBad = true
						if sm.Detail != "" {
							p.smartDetail = sm.Device + " " + sm.Detail
						} else {
							p.smartDetail = sm.Device
						}
					}
				}
				if ms.Health.RAID != nil && ms.Health.RAID.Present && ms.Health.RAID.Degraded {
					p.raidBad = true
					p.raidDetail = ms.Health.RAID.Detail
				}
			}
		}
		points[id] = append(points[id], p)
	}
	mrows.Close()
	if mrows.Err() != nil {
		return nil, mrows.Err()
	}

	var alerts []Alert
	for id, pts := range points {
		if muted[id] {
			continue
		}
		s := serverByID[id]
		rules, ok := rulesByServer[id]
		if !ok {
			rules = baseRules
		}
		alerts = append(alerts, monitorAlertsFromPoints(id, s.Name, rules, pts, now)...)
	}
	return alerts, nil
}

// ---------------- settings API ----------------

type alertSettingsResponse struct {
	ServerID   string         `json:"server_id"`
	Defaults   MonitorRules   `json:"defaults"`
	Settings   map[string]any `json:"settings"`
	Effective  MonitorRules   `json:"effective"`
	MutedUntil *time.Time     `json:"muted_until"`
	Muted      bool           `json:"muted"`
}

func (h *Hub) apiGetAlertSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	if _, err := h.store.GetServer(ctx, id); err != nil {
		writeAPIError(w, err)
		return
	}
	settings := map[string]any{}
	var mutedUntil *time.Time
	var raw []byte
	err := h.store.pool.QueryRow(ctx, `SELECT settings, muted_until FROM server_alert_settings WHERE server_id=$1`, id).Scan(&raw, &mutedUntil)
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &settings)
	}
	base, _, _ := h.store.globalAlertRules(ctx)
	eff := base
	if e2, err := applyMonitorOverrides(eff, settings); err == nil {
		eff = e2
	}
	now := time.Now().UTC()
	writeAPIJSON(w, 200, alertSettingsResponse{
		ServerID: id, Defaults: base, Settings: settings, Effective: eff,
		MutedUntil: mutedUntil, Muted: mutedUntil != nil && mutedUntil.After(now),
	})
}

func (h *Hub) apiPutAlertSettings(w http.ResponseWriter, r *http.Request) {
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
		Settings   map[string]any `json:"settings"`
		MutedUntil *string        `json:"muted_until"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		writeAPIError(w, errBadRequest("validation", "invalid JSON body"))
		return
	}
	if body.Settings == nil {
		body.Settings = map[string]any{}
	}
	baseRules, _, _ := h.store.globalAlertRules(ctx)
	if _, err := applyMonitorOverrides(baseRules, body.Settings); err != nil {
		writeAPIError(w, errBadRequest("validation", err.Error()))
		return
	}
	var mutedUntil *time.Time
	if body.MutedUntil != nil && strings.TrimSpace(*body.MutedUntil) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*body.MutedUntil))
		if err != nil {
			writeAPIError(w, errBadRequest("validation", "muted_until must be RFC3339"))
			return
		}
		t = t.UTC()
		mutedUntil = &t
	}
	raw, _ := json.Marshal(body.Settings)
	if _, err := h.store.pool.Exec(ctx, `
		INSERT INTO server_alert_settings(server_id, settings, muted_until, updated_at)
		VALUES ($1,$2,$3,now())
		ON CONFLICT (server_id) DO UPDATE SET settings=EXCLUDED.settings, muted_until=EXCLUDED.muted_until, updated_at=now()`,
		id, raw, mutedUntil); err != nil {
		writeAPIError(w, err)
		return
	}
	h.svcAudit(ctx, u, "alert_settings_update", "server", id, map[string]any{"settings": body.Settings, "muted_until": mutedUntil})
	eff, _ := applyMonitorOverrides(defaultMonitorRules(), body.Settings)
	now := time.Now().UTC()
	writeAPIJSON(w, 200, alertSettingsResponse{
		ServerID: id, Defaults: defaultMonitorRules(), Settings: body.Settings, Effective: eff,
		MutedUntil: mutedUntil, Muted: mutedUntil != nil && mutedUntil.After(now),
	})
}

// ---------------- global alert thresholds API ----------------

func (h *Hub) apiGetGlobalAlertSettings(w http.ResponseWriter, r *http.Request) {
	eff, stored, err := h.store.globalAlertRules(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{
		"defaults":  defaultMonitorRules(),
		"settings":  stored,
		"effective": eff,
		"global":    true,
	})
}

func (h *Hub) apiPutGlobalAlertSettings(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if u == nil || !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var body struct {
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		writeAPIError(w, errBadRequest("validation", "invalid JSON body"))
		return
	}
	if body.Settings == nil {
		body.Settings = map[string]any{}
	}
	eff, err := applyMonitorOverrides(defaultMonitorRules(), body.Settings)
	if err != nil {
		writeAPIError(w, errBadRequest("validation", err.Error()))
		return
	}
	raw, _ := json.Marshal(body.Settings)
	if _, err := h.store.pool.Exec(r.Context(), `
		INSERT INTO global_alert_settings(id, settings, updated_at) VALUES (1,$1,now())
		ON CONFLICT (id) DO UPDATE SET settings=EXCLUDED.settings, updated_at=now()`, raw); err != nil {
		writeAPIError(w, err)
		return
	}
	h.svcAudit(r.Context(), u, "global_alert_settings_update", "alert_settings", "global", map[string]any{"settings": body.Settings})
	writeAPIJSON(w, 200, map[string]any{"defaults": defaultMonitorRules(), "settings": body.Settings, "effective": eff, "global": true})
}
