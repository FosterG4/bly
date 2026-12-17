package main

import (
	"context"
	"log"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// runMetricsLoop samples the server every MetricsSeconds (default 10 s) and
// posts small batches to /agent/v1/metrics. When the hub is unreachable the
// samples stay in memory (up to 1 hour = 360 samples) and are sent later.
// Specs are collected at start and then once a day (plus on restart).
func runMetricsLoop(ctx context.Context, cfg *Config, client *HubClient) {
	interval := time.Duration(cfg.MetricsSeconds) * time.Second
	if interval < 2*time.Second {
		interval = 10 * time.Second
	}
	col := newMetricsCollector()
	col.Prime()

	const maxBuffered = 360
	var buf []proto.MetricSample
	var specs *proto.ServerSpecs
	specsAt := time.Time{}
	lastLog := time.Time{}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			now = now.UTC()
			s, err := col.Sample(ctx, now)
			if err != nil {
				continue
			}
			buf = append(buf, s)
			if len(buf) > maxBuffered {
				buf = buf[len(buf)-maxBuffered:]
			}
			if specs == nil && (specsAt.IsZero() || now.Sub(specsAt) >= 24*time.Hour) {
				sp := col.CollectSpecs(ctx, now)
				specs = &sp
				specsAt = now
			}
			batch := proto.MetricsBatch{
				ProtocolVersion: proto.ProtocolVersion,
				AgentVersion:    agentVersion,
				SentAt:          time.Now().UTC(),
				Specs:           specs,
				Samples:         append([]proto.MetricSample(nil), buf...),
			}
			cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
			_, err = client.SendMetrics(cctx, batch)
			cancel()
			if err == nil {
				buf = buf[:0]
				specs = nil
				continue
			}
			if time.Since(lastLog) > 5*time.Minute {
				lastLog = time.Now()
				log.Printf("[agent] metrics upload failed (buffering %d samples): %v", len(buf), err)
			}
		}
	}
}
