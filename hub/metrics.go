package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	maxMetricsBatch     = 400
	metricsRawRetention = 25 * time.Hour
	metricsRollupRetain = 8 * 24 * time.Hour
	metrics15mRetention = 91 * 24 * time.Hour
)

// ServerMetricsSummary is the small indicator set shown in the server list.
type ServerMetricsSummary struct {
	At          time.Time `json:"at"`
	CPUPct      *float64  `json:"cpu_pct,omitempty"`
	MemAvailPct *float64  `json:"mem_avail_pct,omitempty"`
	DiskMaxPct  *float64  `json:"disk_max_pct,omitempty"`
	IOBusyPct   *float64  `json:"io_busy_pct,omitempty"`
	NetRxBps    *float64  `json:"net_rx_bps,omitempty"`
	NetTxBps    *float64  `json:"net_tx_bps,omitempty"`
}

// handleAgentMetrics implements POST /agent/v1/metrics.
func (h *Hub) handleAgentMetrics(w http.ResponseWriter, r *http.Request) {
	serverID, err := h.resolveAgent(r)
	if err != nil {
		writeErr(w, authStatus(err), err)
		return
	}
	var req proto.MetricsBatch
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid metrics payload: %w", err))
		return
	}
	if req.ProtocolVersion != proto.ProtocolVersion {
		writeErr(w, http.StatusUpgradeRequired, fmt.Errorf("protocol version %q not supported (hub uses %s)", req.ProtocolVersion, proto.ProtocolVersion))
		return
	}
	if len(req.Samples) > maxMetricsBatch {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("too many samples in one batch (%d > %d)", len(req.Samples), maxMetricsBatch))
		return
	}
	ctx := r.Context()
	now := time.Now().UTC()
	earliest := now.Add(-3 * time.Hour)
	latest := now.Add(5 * time.Minute)

	// Reject batches that belong to a server the agent is not (resolveAgent
	// always binds serverID to the client certificate).
	sanitizeMetricsBatch(&req, earliest, latest)

	accepted := 0
	batch := &pgx.Batch{}
	for _, s := range req.Samples {
		diskMax, ioMax, rx, tx := deriveMetrics(s)
		cpu := roundPtr(s.CPU.UsagePct)
		var memAvail *float64
		if s.Mem.TotalBytes > 0 {
			memAvail = roundPtr(100 * float64(s.Mem.AvailableBytes) / float64(s.Mem.TotalBytes))
		}
		raw, _ := json.Marshal(s)
		batch.Queue(`
			INSERT INTO metric_samples(server_id, at, cpu_pct, mem_avail_pct, disk_max_pct, io_busy_pct, net_rx_bps, net_tx_bps, data)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (server_id, at) DO NOTHING`,
			serverID, s.At, cpu, memAvail, diskMax, ioMax, rx, tx, raw)
		accepted++
	}
	if req.Specs != nil {
		sanitizeSpecs(req.Specs)
		raw, _ := json.Marshal(req.Specs)
		batch.Queue(`
			INSERT INTO server_specs(server_id, specs, collected_at, updated_at)
			VALUES ($1,$2,$3,now())
			ON CONFLICT (server_id) DO UPDATE SET specs=EXCLUDED.specs, collected_at=EXCLUDED.collected_at, updated_at=now()`,
			serverID, raw, req.Specs.CollectedAt)
	}
	if batch.Len() > 0 {
		br := h.store.pool.SendBatch(ctx, batch)
		for i := 0; i < batch.Len(); i++ {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				writeErr(w, http.StatusInternalServerError, fmt.Errorf("store metrics: %w", err))
				return
			}
		}
		_ = br.Close()
	}
	// Touch heartbeat metadata only through the normal sync; metrics do not
	// change server state or run status.
	writeJSON(w, http.StatusOK, proto.MetricsAck{Accepted: accepted})
}

func sanitizeMetricsBatch(req *proto.MetricsBatch, earliest, latest time.Time) {
	kept := req.Samples[:0]
	for _, s := range req.Samples {
		if s.At.IsZero() {
			continue
		}
		s.At = s.At.UTC()
		if s.At.After(latest) {
			s.At = latest
		}
		if s.At.Before(earliest) {
			continue // stale beyond the 1 h buffer window
		}
		s.UptimeSec = math.Max(0, s.UptimeSec)
		if len(s.Disks) > 64 {
			s.Disks = s.Disks[:64]
		}
		for i := range s.Disks {
			s.Disks[i].Device = truncate(s.Disks[i].Device, 128)
			s.Disks[i].Mountpoint = truncate(s.Disks[i].Mountpoint, 256)
			s.Disks[i].FSType = truncate(s.Disks[i].FSType, 32)
		}
		if len(s.IO) > 64 {
			s.IO = s.IO[:64]
		}
		if len(s.Net) > 64 {
			s.Net = s.Net[:64]
		}
		if len(s.TopCPU) > 10 {
			s.TopCPU = s.TopCPU[:10]
		}
		if len(s.TopMem) > 10 {
			s.TopMem = s.TopMem[:10]
		}
		if len(s.TopIO) > 10 {
			s.TopIO = s.TopIO[:10]
		}
		for _, list := range [][]proto.ProcSample{s.TopCPU, s.TopMem, s.TopIO} {
			for i := range list {
				list[i].Name = truncate(list[i].Name, 64)
			}
		}
		if len(s.Services) > 64 {
			s.Services = s.Services[:64]
		}
		for i := range s.Services {
			s.Services[i].Name = truncate(s.Services[i].Name, 64)
			s.Services[i].Group = truncate(s.Services[i].Group, 32)
			s.Services[i].Status = truncate(s.Services[i].Status, 32)
		}
		if s.Health != nil {
			if len(s.Health.SMART) > 32 {
				s.Health.SMART = s.Health.SMART[:32]
			}
			for i := range s.Health.SMART {
				s.Health.SMART[i].Device = truncate(s.Health.SMART[i].Device, 128)
				s.Health.SMART[i].Detail = truncate(s.Health.SMART[i].Detail, 200)
			}
			if s.Health.RAID != nil {
				s.Health.RAID.Detail = truncate(s.Health.RAID.Detail, 800)
			}
		}
		kept = append(kept, s)
	}
	req.Samples = kept
}

func sanitizeSpecs(sp *proto.ServerSpecs) {
	sp.Hostname = truncate(sp.Hostname, 255)
	sp.OS = truncate(sp.OS, 128)
	sp.Kernel = truncate(sp.Kernel, 128)
	sp.Virt = truncate(sp.Virt, 64)
	sp.Panel = truncate(sp.Panel, 64)
	sp.CPUModel = truncate(sp.CPUModel, 160)
	if len(sp.IPs) > 32 {
		sp.IPs = sp.IPs[:32]
	}
	for i := range sp.IPs {
		sp.IPs[i] = truncate(sp.IPs[i], 64)
	}
	if len(sp.Disks) > 64 {
		sp.Disks = sp.Disks[:64]
	}
	for i := range sp.Disks {
		sp.Disks[i].Name = truncate(sp.Disks[i].Name, 64)
		sp.Disks[i].Model = truncate(sp.Disks[i].Model, 160)
		switch sp.Disks[i].Media {
		case "ssd", "hdd", "unknown":
		default:
			sp.Disks[i].Media = "unknown"
		}
	}
	if len(sp.Filesystems) > 128 {
		sp.Filesystems = sp.Filesystems[:128]
	}
	for i := range sp.Filesystems {
		sp.Filesystems[i].Device = truncate(sp.Filesystems[i].Device, 128)
		sp.Filesystems[i].Mountpoint = truncate(sp.Filesystems[i].Mountpoint, 256)
		sp.Filesystems[i].FSType = truncate(sp.Filesystems[i].FSType, 32)
	}
	if len(sp.NICs) > 64 {
		sp.NICs = sp.NICs[:64]
	}
	for i := range sp.NICs {
		sp.NICs[i].Name = truncate(sp.NICs[i].Name, 64)
	}
}

func roundPtr(v float64) *float64 {
	if v < 0 || v > 100 {
		v = math.Max(0, math.Min(100, v))
	}
	r := math.Round(v*100) / 100
	return &r
}

// deriveMetrics returns disk max used %, max disk busy %, total net rx/tx bps.
// Returns nil pointers when the corresponding data was not reported.
func deriveMetrics(s proto.MetricSample) (diskMax, ioMax, rx, tx *float64) {
	if len(s.Disks) > 0 {
		m := 0.0
		for _, d := range s.Disks {
			if d.UsedPct > m {
				m = d.UsedPct
			}
		}
		diskMax = roundPtr(m)
	}
	if len(s.IO) > 0 {
		m := 0.0
		for _, d := range s.IO {
			if d.BusyPct > m {
				m = d.BusyPct
			}
		}
		ioMax = roundPtr(m)
	}
	if len(s.Net) > 0 {
		var r, t float64
		for _, n := range s.Net {
			r += n.RxBps
			t += n.TxBps
		}
		rx = &r
		tx = &t
	}
	return
}

// ---------------- API ----------------

/*
MetricPoint is one chart point. Avg/Max are aggregated per bucket; for raw
samples avg == max. Fields are omitted when no data was available.
*/
type MetricPoint struct {
	At            time.Time `json:"at"`
	CPUPct        *float64  `json:"cpu_pct,omitempty"`
	CPUMax        *float64  `json:"cpu_max,omitempty"`
	MemAvailPct   *float64  `json:"mem_avail_pct,omitempty"`
	MemAvailMin   *float64  `json:"mem_avail_min,omitempty"`
	DiskMaxPct    *float64  `json:"disk_max_pct,omitempty"`
	DiskMaxPctMax *float64  `json:"disk_max_pct_max,omitempty"`
	IOBusyPct     *float64  `json:"io_busy_pct,omitempty"`
	IOBusyPctMax  *float64  `json:"io_busy_pct_max,omitempty"`
	NetRxBps      *float64  `json:"net_rx_bps,omitempty"`
	NetRxBpsMax   *float64  `json:"net_rx_bps_max,omitempty"`
	NetTxBps      *float64  `json:"net_tx_bps,omitempty"`
	NetTxBpsMax   *float64  `json:"net_tx_bps_max,omitempty"`
}

type metricsAPIResponse struct {
	ServerID  string              `json:"server_id"`
	Range     string              `json:"range"`
	Source    string              `json:"source"` // raw | rollup_1m | rollup_15m
	BucketSec int                 `json:"bucket_sec"`
	Since     time.Time           `json:"since"`
	Points    []MetricPoint       `json:"points"`
	Current   *proto.MetricSample `json:"current,omitempty"`
	CurrentAt *time.Time          `json:"current_at,omitempty"`
	Specs     *proto.ServerSpecs  `json:"specs,omitempty"`
	SpecsAt   *time.Time          `json:"specs_at,omitempty"`
}

func f8p(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func roundF8(v pgtype.Float8) *float64 {
	if !v.Valid {
		return nil
	}
	return roundPtr(v.Float64)
}

func (h *Hub) apiServerMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	// Ensure the server exists (404 for unknown ids).
	if _, err := h.store.GetServer(ctx, id); err != nil {
		writeAPIError(w, err)
		return
	}
	rng := strings.TrimSpace(r.URL.Query().Get("range"))
	if rng == "" {
		rng = "1h"
	}
	now := time.Now().UTC()
	resp := metricsAPIResponse{ServerID: id, Range: rng, Points: []MetricPoint{}}
	var since time.Time
	var step int

	switch rng {
	case "1h":
		since = now.Add(-time.Hour)
		resp.Source = "raw"
		resp.BucketSec = 10
		rows, err := h.store.pool.Query(ctx, `
			SELECT at, cpu_pct, mem_avail_pct, disk_max_pct, io_busy_pct, net_rx_bps, net_tx_bps, data
			FROM metric_samples WHERE server_id=$1 AND at >= $2 ORDER BY at ASC LIMIT 1000`, id, since)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		for rows.Next() {
			var at time.Time
			var cpu, mem, disk, io, rx, tx pgtype.Float8
			var data []byte
			if err := rows.Scan(&at, &cpu, &mem, &disk, &io, &rx, &tx, &data); err != nil {
				rows.Close()
				writeErr(w, 500, err)
				return
			}
			var ms proto.MetricSample
			_ = json.Unmarshal(data, &ms)
			c, m, d, b, rr, tt := roundF8(cpu), roundF8(mem), roundF8(disk), roundF8(io), roundF8(rx), roundF8(tx)
			resp.Points = append(resp.Points, MetricPoint{
				At: at.UTC(), CPUPct: c, CPUMax: c, MemAvailPct: m, MemAvailMin: m,
				DiskMaxPct: d, DiskMaxPctMax: d, IOBusyPct: b, IOBusyPctMax: b,
				NetRxBps: rr, NetRxBpsMax: rr, NetTxBps: tt, NetTxBpsMax: tt,
			})
		}
		rows.Close()
	case "24h":
		since = now.Add(-24 * time.Hour)
		resp.Source = "raw"
		step = 360 // 6 minute buckets -> <= 240 points
		resp.BucketSec = step
		rows, err := h.store.pool.Query(ctx, `
			SELECT to_timestamp(floor(extract(epoch from at)/$3::float8)*$3::float8) AS b,
			       AVG(cpu_pct), MAX(cpu_pct), AVG(mem_avail_pct), MIN(mem_avail_pct),
			       AVG(disk_max_pct), MAX(disk_max_pct), AVG(io_busy_pct), MAX(io_busy_pct),
			       AVG(net_rx_bps), MAX(net_rx_bps), AVG(net_tx_bps), MAX(net_tx_bps)
			FROM metric_samples WHERE server_id=$1 AND at >= $2
			GROUP BY b ORDER BY b ASC`, id, since, step)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		for rows.Next() {
			var at time.Time
			var cpuA, cpuM, memA, memM, dA, dM, ioA, ioM, rxA, rxM, txA, txM pgtype.Float8
			if err := rows.Scan(&at, &cpuA, &cpuM, &memA, &memM, &dA, &dM, &ioA, &ioM, &rxA, &rxM, &txA, &txM); err != nil {
				rows.Close()
				writeErr(w, 500, err)
				return
			}
			resp.Points = append(resp.Points, MetricPoint{
				At: at.UTC(), CPUPct: roundF8(cpuA), CPUMax: roundF8(cpuM),
				MemAvailPct: roundF8(memA), MemAvailMin: roundF8(memM),
				DiskMaxPct: roundF8(dA), DiskMaxPctMax: roundF8(dM),
				IOBusyPct: roundF8(ioA), IOBusyPctMax: roundF8(ioM),
				NetRxBps: roundF8(rxA), NetRxBpsMax: roundF8(rxM),
				NetTxBps: roundF8(txA), NetTxBpsMax: roundF8(txM),
			})
		}
		rows.Close()
	case "7d", "90d":
		var rollStep int
		if rng == "7d" {
			since = now.Add(-7 * 24 * time.Hour)
			rollStep, step, resp.Source = 60, 42*60, "rollup_1m"
		} else {
			since = now.Add(-90 * 24 * time.Hour)
			rollStep, step, resp.Source = 900, 6*3600, "rollup_15m"
		}
		resp.BucketSec = step
		rows, err := h.store.pool.Query(ctx, `
			SELECT to_timestamp(floor(extract(epoch from bucket)/$4::float8)*$4::float8) AS b,
			       AVG(cpu_avg), MAX(cpu_max), AVG(mem_avail_avg), MIN(mem_avail_min),
			       AVG(disk_avg), MAX(disk_max), AVG(io_avg), MAX(io_max),
			       AVG(net_rx_avg), MAX(net_rx_max), AVG(net_tx_avg), MAX(net_tx_max)
			FROM metric_rollups WHERE server_id=$1 AND step_sec=$2 AND bucket >= $3
			GROUP BY b ORDER BY b ASC`, id, rollStep, since, step)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		for rows.Next() {
			var at time.Time
			var cpuA, cpuM, memA, memM, dA, dM, ioA, ioM, rxA, rxM, txA, txM pgtype.Float8
			if err := rows.Scan(&at, &cpuA, &cpuM, &memA, &memM, &dA, &dM, &ioA, &ioM, &rxA, &rxM, &txA, &txM); err != nil {
				rows.Close()
				writeErr(w, 500, err)
				return
			}
			resp.Points = append(resp.Points, MetricPoint{
				At: at.UTC(), CPUPct: roundF8(cpuA), CPUMax: roundF8(cpuM),
				MemAvailPct: roundF8(memA), MemAvailMin: roundF8(memM),
				DiskMaxPct: roundF8(dA), DiskMaxPctMax: roundF8(dM),
				IOBusyPct: roundF8(ioA), IOBusyPctMax: roundF8(ioM),
				NetRxBps: roundF8(rxA), NetRxBpsMax: roundF8(rxM),
				NetTxBps: roundF8(txA), NetTxBpsMax: roundF8(txM),
			})
		}
		rows.Close()
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("range must be 1h, 24h, 7d or 90d"))
		return
	}
	resp.Since = since

	// Latest raw sample + specs.
	var curData []byte
	var curAt time.Time
	if err := h.store.pool.QueryRow(ctx, `SELECT at, data FROM metric_samples WHERE server_id=$1 ORDER BY at DESC LIMIT 1`, id).Scan(&curAt, &curData); err == nil {
		var ms proto.MetricSample
		if json.Unmarshal(curData, &ms) == nil {
			resp.Current = &ms
			curAt = curAt.UTC()
			resp.CurrentAt = &curAt
		}
	}
	var specsRaw []byte
	var specsAt time.Time
	if err := h.store.pool.QueryRow(ctx, `SELECT specs, collected_at FROM server_specs WHERE server_id=$1`, id).Scan(&specsRaw, &specsAt); err == nil && len(specsRaw) > 0 {
		var sp proto.ServerSpecs
		if json.Unmarshal(specsRaw, &sp) == nil {
			resp.Specs = &sp
			t := specsAt.UTC()
			resp.SpecsAt = &t
		}
	}
	writeAPIJSON(w, 200, resp)
}

// loadMetricsSummaries returns the latest sample indicators per server for the
// server list. Servers without recent samples are simply absent from the map.
func (h *Hub) loadMetricsSummaries(ctx context.Context, ids []string) map[string]*ServerMetricsSummary {
	out := map[string]*ServerMetricsSummary{}
	if len(ids) == 0 {
		return out
	}
	rows, err := h.store.pool.Query(ctx, `
		SELECT DISTINCT ON (server_id)
		       server_id::text, at, cpu_pct, mem_avail_pct, disk_max_pct, io_busy_pct, net_rx_bps, net_tx_bps
		FROM metric_samples
		WHERE server_id = ANY($1::uuid[]) AND at > now() - interval '1 hour'
		ORDER BY server_id, at DESC`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at time.Time
		var cpu, mem, disk, io, rx, tx pgtype.Float8
		if err := rows.Scan(&id, &at, &cpu, &mem, &disk, &io, &rx, &tx); err != nil {
			continue
		}
		out[id] = &ServerMetricsSummary{
			At: at.UTC(), CPUPct: f8p(cpu), MemAvailPct: f8p(mem), DiskMaxPct: f8p(disk),
			IOBusyPct: f8p(io), NetRxBps: f8p(rx), NetTxBps: f8p(tx),
		}
	}
	return out
}

// ---------------- partitions, rollups, retention ----------------

// startMonitoring maintains time partitions, rolls raw samples into 1-minute
// and 15-minute aggregates and applies retention (raw 24 h, 1 m 7 d, 15 m 90 d).
func startMonitoring(ctx context.Context, pool *pgxpool.Pool) {
	// Create today's partitions synchronously before the hub accepts samples,
	// then roll up and enforce retention every minute in the background.
	if err := maintainMonitoring(ctx, pool, time.Now().UTC()); err != nil {
		log.Printf("[monitoring] initial maintenance: %v", err)
	}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := maintainMonitoring(ctx, pool, time.Now().UTC()); err != nil {
					log.Printf("[monitoring] maintenance: %v", err)
				}
			}
		}
	}()
}

func maintainMonitoring(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	now = now.UTC()
	// Daily raw partitions: yesterday..tomorrow; monthly rollup partitions: this
	// month and next month. Older partition tables are dropped by retention.
	for d := -1; d <= 1; d++ {
		day := now.AddDate(0, 0, d)
		start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 0, 1)
		name := "metric_samples_" + start.Format("20060102")
		if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s PARTITION OF metric_samples FOR VALUES FROM ('%s') TO ('%s')`,
			name, start.Format(time.RFC3339), end.Format(time.RFC3339))); err != nil && !isDuplicateTableErr(err) {
			return fmt.Errorf("create partition %s: %w", name, err)
		}
	}
	for m := 0; m <= 1; m++ {
		first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, m, 0)
		next := first.AddDate(0, 1, 0)
		name := "metric_rollups_" + first.Format("200601")
		if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s PARTITION OF metric_rollups FOR VALUES FROM ('%s') TO ('%s')`,
			name, first.Format(time.RFC3339), next.Format(time.RFC3339))); err != nil && !isDuplicateTableErr(err) {
			return fmt.Errorf("create partition %s: %w", name, err)
		}
	}

	// 1-minute rollups from raw samples (recompute the last 15 minutes).
	if _, err := pool.Exec(ctx, `
		INSERT INTO metric_rollups (server_id, bucket, step_sec, cpu_avg, cpu_max, mem_avail_avg, mem_avail_min,
			disk_avg, disk_max, io_avg, io_max, net_rx_avg, net_rx_max, net_tx_avg, net_tx_max, samples)
		SELECT server_id, date_bin('1 minute', at, '2000-01-01 00:00:00+00'::timestamptz), 60,
			AVG(cpu_pct), MAX(cpu_pct), AVG(mem_avail_pct), MIN(mem_avail_pct),
			AVG(disk_max_pct), MAX(disk_max_pct), AVG(io_busy_pct), MAX(io_busy_pct),
			AVG(net_rx_bps), MAX(net_rx_bps), AVG(net_tx_bps), MAX(net_tx_bps), COUNT(*)
		FROM metric_samples
		WHERE at >= now() - interval '15 minutes' AND at < date_trunc('minute', now())
		GROUP BY server_id, date_bin('1 minute', at, '2000-01-01 00:00:00+00'::timestamptz)
		ON CONFLICT (server_id, bucket, step_sec) DO UPDATE SET
			cpu_avg=EXCLUDED.cpu_avg, cpu_max=EXCLUDED.cpu_max,
			mem_avail_avg=EXCLUDED.mem_avail_avg, mem_avail_min=EXCLUDED.mem_avail_min,
			disk_avg=EXCLUDED.disk_avg, disk_max=EXCLUDED.disk_max,
			io_avg=EXCLUDED.io_avg, io_max=EXCLUDED.io_max,
			net_rx_avg=EXCLUDED.net_rx_avg, net_rx_max=EXCLUDED.net_rx_max,
			net_tx_avg=EXCLUDED.net_tx_avg, net_tx_max=EXCLUDED.net_tx_max, samples=EXCLUDED.samples`); err != nil {
		return fmt.Errorf("rollup 1m: %w", err)
	}

	// 15-minute rollups from the 1-minute rows (recompute the last hour).
	if _, err := pool.Exec(ctx, `
		INSERT INTO metric_rollups (server_id, bucket, step_sec, cpu_avg, cpu_max, mem_avail_avg, mem_avail_min,
			disk_avg, disk_max, io_avg, io_max, net_rx_avg, net_rx_max, net_tx_avg, net_tx_max, samples)
		SELECT server_id, date_bin('15 minutes', bucket, '2000-01-01 00:00:00+00'::timestamptz), 900,
			AVG(cpu_avg), MAX(cpu_max), AVG(mem_avail_avg), MIN(mem_avail_min),
			AVG(disk_avg), MAX(disk_max), AVG(io_avg), MAX(io_max),
			AVG(net_rx_avg), MAX(net_rx_max), AVG(net_tx_avg), MAX(net_tx_max), COALESCE(SUM(samples), 0)::int
		FROM metric_rollups
		WHERE step_sec=60 AND bucket >= now() - interval '75 minutes' AND bucket < now() - interval '15 minutes'
		GROUP BY server_id, date_bin('15 minutes', bucket, '2000-01-01 00:00:00+00'::timestamptz)
		ON CONFLICT (server_id, bucket, step_sec) DO UPDATE SET
			cpu_avg=EXCLUDED.cpu_avg, cpu_max=EXCLUDED.cpu_max,
			mem_avail_avg=EXCLUDED.mem_avail_avg, mem_avail_min=EXCLUDED.mem_avail_min,
			disk_avg=EXCLUDED.disk_avg, disk_max=EXCLUDED.disk_max,
			io_avg=EXCLUDED.io_avg, io_max=EXCLUDED.io_max,
			net_rx_avg=EXCLUDED.net_rx_avg, net_rx_max=EXCLUDED.net_rx_max,
			net_tx_avg=EXCLUDED.net_tx_avg, net_tx_max=EXCLUDED.net_tx_max, samples=EXCLUDED.samples`); err != nil {
		return fmt.Errorf("rollup 15m: %w", err)
	}

	// Retention.
	if _, err := pool.Exec(ctx, `DELETE FROM metric_samples WHERE at < now() - interval '25 hours'`); err != nil {
		return fmt.Errorf("retention raw: %w", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM metric_rollups WHERE step_sec=60 AND bucket < now() - interval '8 days'`); err != nil {
		return fmt.Errorf("retention 1m: %w", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM metric_rollups WHERE step_sec=900 AND bucket < now() - interval '91 days'`); err != nil {
		return fmt.Errorf("retention 15m: %w", err)
	}
	// Drop raw daily partition tables older than 3 days.
	for d := 3; d <= 30; d++ {
		day := now.AddDate(0, 0, -d)
		_, _ = pool.Exec(ctx, fmt.Sprintf(`DROP TABLE IF EXISTS metric_samples_%s`, day.Format("20060102")))
		_ = day
	}
	return nil
}

func isDuplicateTableErr(err error) bool {
	// 42P07 duplicate_table; 23505 shouldn't happen for DDL.
	return strings.Contains(err.Error(), "already exists") || strings.Contains(err.Error(), "42P07")
}
