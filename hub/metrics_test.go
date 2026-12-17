package main

import (
	"testing"
	"time"

	"github.com/gbackup/gbackup/proto"
)

func TestDeriveMetricsAndSanitize(t *testing.T) {
	s := proto.MetricSample{
		At:    time.Now().UTC(),
		Mem:   proto.MemSample{TotalBytes: 1000, AvailableBytes: 250},
		Disks: []proto.FilesystemUse{{UsedPct: 61.5}, {UsedPct: 88.25}},
		IO:    []proto.DiskIOSample{{BusyPct: 12}, {BusyPct: 95.5}},
		Net:   []proto.NetSample{{RxBps: 100, TxBps: 50}, {RxBps: 25, TxBps: 10}},
	}
	disk, io, rx, tx := deriveMetrics(s)
	if disk == nil || *disk != 88.25 {
		t.Fatalf("disk = %v", disk)
	}
	if io == nil || *io != 95.5 {
		t.Fatalf("io = %v", io)
	}
	if rx == nil || *rx != 125 || tx == nil || *tx != 60 {
		t.Fatalf("net = %v %v", rx, tx)
	}
	// Empty slices mean "not available" -> nil, never 0.
	d2, i2, r2, t2 := deriveMetrics(proto.MetricSample{})
	if d2 != nil || i2 != nil || r2 != nil || t2 != nil {
		t.Fatal("unavailable metrics must be nil, not 0")
	}

	now := time.Now().UTC()
	b := proto.MetricsBatch{
		Samples: []proto.MetricSample{
			{At: now.Add(-10 * time.Second)},
			{At: now.Add(-5 * time.Hour)}, // too old, dropped
			{At: time.Time{}},             // zero, dropped
			{At: now.Add(2 * time.Hour)},  // clamped to latest
		},
	}
	sanitizeMetricsBatch(&b, now.Add(-3*time.Hour), now.Add(5*time.Minute))
	if len(b.Samples) != 2 {
		t.Fatalf("kept = %d", len(b.Samples))
	}
	if b.Samples[1].At.After(now.Add(5 * time.Minute)) {
		t.Fatalf("future timestamp not clamped: %v", b.Samples[1].At)
	}

	sp := proto.ServerSpecs{Hostname: "h", Disks: []proto.DiskSpec{{Name: "sda", Media: "weird"}}}
	sanitizeSpecs(&sp)
	if sp.Disks[0].Media != "unknown" {
		t.Fatalf("media = %q", sp.Disks[0].Media)
	}
}
