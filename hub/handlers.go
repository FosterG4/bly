package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// validateTemplateSpec checks a desired job spec before it is stored.
func validateTemplateSpec(spec map[string]any) error {
	if spec == nil {
		return errors.New("spec is required")
	}
	name := strings.TrimSpace(fmt.Sprint(spec["job_name"]))
	if name == "" || name == "<nil>" {
		return errors.New("spec.job_name is required")
	}
	method := strings.ToLower(fmt.Sprint(spec["backup_method"]))
	switch method {
	case "compressed", "incremental":
	default:
		return errors.New("spec.backup_method must be compressed or incremental")
	}
	typ := strings.ToLower(fmt.Sprint(spec["backup_type"]))
	switch typ {
	case "full", "home", "data", "mail", "directory", "custom":
	default:
		return errors.New("spec.backup_type must be full, home, data, mail, directory or custom")
	}
	cron, _ := spec["cron"].(string)
	if (spec["schedule"] == "custom" || cron != "") && len(strings.Fields(cron)) != 5 {
		return errors.New("spec.cron must have 5 fields")
	}
	if v, ok := spec["max_retries"]; ok {
		if n, ok := v.(float64); !ok || n < 0 || n > 100 {
			return errors.New("spec.max_retries must be 0..100")
		}
	}
	if v, ok := spec["backup_path"]; ok {
		s := fmt.Sprint(v)
		if s == "" {
			return errors.New("spec.backup_path must not be empty")
		}
	}
	return nil
}


func mustServers(ctx context.Context, h *Hub) []Server {
	s, _ := h.store.ListServers(ctx, "")
	return s
}


// handleMetrics exposes Prometheus text metrics.
func (h *Hub) handleMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers, _ := h.store.ListServers(ctx, "")
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP gbackup_servers_total Number of registered servers.\n# TYPE gbackup_servers_total gauge\ngbackup_servers_total %d\n", len(servers))
	now := time.Now().UTC()
	for _, s := range servers {
		seen := 0
		if s.LastSeenAt != nil {
			seen = int(now.Sub(*s.LastSeenAt).Seconds())
		}
		healthy := 0
		if s.LastSeenAt != nil && now.Sub(*s.LastSeenAt) < h.alerts.HeartbeatAfter {
			healthy = 1
		}
		if s.LastSeenAt != nil {
			fmt.Fprintf(&b, "gbackup_server_heartbeat_age_seconds{server=%q,client=%q} %d\n", s.Name, s.ClientName, seen)
		}
		fmt.Fprintf(&b, "gbackup_server_healthy{server=%q,client=%q} %d\n", s.Name, s.ClientName, healthy)
		for _, d := range s.Disk {
			total, _ := d["total_bytes"].(float64)
			free, _ := d["free_bytes"].(float64)
			used, _ := d["used_bytes"].(float64)
			path, _ := d["path"].(string)
			fmt.Fprintf(&b, "gbackup_disk_total_bytes{server=%q,path=%q} %.0f\n", s.Name, path, total)
			fmt.Fprintf(&b, "gbackup_disk_free_bytes{server=%q,path=%q} %.0f\n", s.Name, path, free)
			fmt.Fprintf(&b, "gbackup_disk_used_bytes{server=%q,path=%q} %.0f\n", s.Name, path, used)
		}
	}
	var driftCount int
	_ = h.store.pool.QueryRow(ctx, `SELECT count(*) FROM job_drift`).Scan(&driftCount)
	fmt.Fprintf(&b, "# HELP gbackup_drift_total Drift entries across all servers.\n# TYPE gbackup_drift_total gauge\ngbackup_drift_total %d\n", driftCount)
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}
