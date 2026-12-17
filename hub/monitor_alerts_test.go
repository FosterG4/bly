package main

import (
	"testing"
	"time"
)

func fp(v float64) *float64 { return &v }

func TestApplyMonitorOverrides(t *testing.T) {
	def := defaultMonitorRules()
	if def.CPUWarn != 85 || def.CPUCrit != 95 || def.CPUFor != 600 || def.MemWarn != 15 || def.MemCrit != 5 || def.MemFor != 300 ||
		def.DiskWarn != 85 || def.DiskFor != 300 || def.IOWarn != 85 || def.IOFor != 600 || def.LoadWarn != 1.5 || def.LoadCrit != 3 || def.LoadFor != 600 {
		t.Fatalf("defaults off: %+v", def)
	}
	got, err := applyMonitorOverrides(def, map[string]any{"cpu_warn_pct": float64(50), "cpu_for_sec": float64(60), "load_warn": float64(2)})
	if err != nil || got.CPUWarn != 50 || got.CPUFor != 60 || got.LoadWarn != 2 || got.CPUCrit != 95 {
		t.Fatalf("override: %+v err=%v", got, err)
	}
	bad := []map[string]any{
		{"nope": float64(1)},
		{"cpu_warn_pct": float64(0)},
		{"cpu_warn_pct": float64(101)},
		{"cpu_warn_pct": float64(96)},                      // > crit 95
		{"mem_warn_pct": float64(3)},                       // < mem crit 5
		{"disk_crit_pct": float64(50)},                     // < disk warn 85
		{"io_for_sec": float64(5)},                         // too short
		{"io_for_sec": float64(12.5)},                      // not whole
		{"load_warn": "high"},                              // wrong type
		{"load_warn": float64(5), "load_crit": float64(3)}, // crit < warn
	}
	for _, m := range bad {
		if _, err := applyMonitorOverrides(defaultMonitorRules(), m); err == nil {
			t.Errorf("expected rejection for %v", m)
		}
	}
}

func pts(now time.Time, n int, every time.Duration, fn func(i int, p *monitorPoint)) []monitorPoint {
	out := make([]monitorPoint, 0, n)
	for i := 0; i < n; i++ {
		p := monitorPoint{at: now.Add(-time.Duration(n-1-i) * every)}
		if fn != nil {
			fn(i, &p)
		}
		out = append(out, p)
	}
	return out
}

func TestMonitorAlertsCPUSustained(t *testing.T) {
	now := time.Now().UTC()
	rules := defaultMonitorRules()
	rules.CPUFor = 60 // 6+ samples at 10s

	// 7 samples over 60s at 97% -> critical CPU alert.
	hot := pts(now, 7, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(97) })
	alerts := monitorAlertsFromPoints("s1", "srv", rules, hot, now)
	if len(alerts) != 1 || alerts[0].Kind != "monitor_cpu" || alerts[0].Level != "error" {
		t.Fatalf("hot alerts = %+v", alerts)
	}
	if alerts[0].Since == "" || alerts[0].Message == "" {
		t.Fatalf("alert missing since/message: %+v", alerts[0])
	}

	// 88% -> warning.
	warm := pts(now, 7, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(88) })
	al := monitorAlertsFromPoints("s1", "srv", rules, warm, now)
	if len(al) != 1 || al[0].Level != "warn" {
		t.Fatalf("warm alerts = %+v", al)
	}

	// Query a few seconds after the latest sample (normal API timing) with a
	// 20 s duration: three samples over 20 s must still alert.
	rules20 := defaultMonitorRules()
	rules20.CPUFor = 20
	hot20 := pts(now.Add(-3*time.Second), 3, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(99) })
	if al := monitorAlertsFromPoints("s1", "srv", rules20, hot20, now); len(al) != 1 || al[0].Kind != "monitor_cpu" {
		t.Fatalf("20s window between samples must alert: %+v", al)
	}

	// Only 30s of history -> duration not reached, no alert.
	short := pts(now, 4, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(99) })
	if al := monitorAlertsFromPoints("s1", "srv", rules, short, now); len(al) != 0 {
		t.Fatalf("short must not alert: %+v", al)
	}

	// A single dip below threshold breaks the sustained condition.
	dip := pts(now, 7, 10*time.Second, func(i int, p *monitorPoint) {
		if i == 3 {
			p.cpu = fp(40)
		} else {
			p.cpu = fp(97)
		}
	})
	if al := monitorAlertsFromPoints("s1", "srv", rules, dip, now); len(al) != 0 {
		t.Fatalf("dip must break sustained alert: %+v", al)
	}

	// Stale latest sample (agent down) -> no threshold alert.
	stale := pts(now.Add(-3*time.Minute), 7, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(99) })
	if al := monitorAlertsFromPoints("s1", "srv", rules, stale, now); len(al) != 0 {
		t.Fatalf("stale must not alert: %+v", al)
	}
	// Resolves when load stops (recent samples normal).
	recovered := pts(now, 7, 10*time.Second, func(_ int, p *monitorPoint) { p.cpu = fp(5) })
	if al := monitorAlertsFromPoints("s1", "srv", rules, recovered, now); len(al) != 0 {
		t.Fatalf("recovered must not alert: %+v", al)
	}
}

func TestMonitorAlertsOtherRules(t *testing.T) {
	now := time.Now().UTC()
	rules := defaultMonitorRules()
	rules.MemFor, rules.DiskFor, rules.IOFor, rules.LoadFor = 30, 30, 30, 30

	// Available RAM below 5% -> critical (lower is worse).
	mem := pts(now, 5, 10*time.Second, func(_ int, p *monitorPoint) { p.memAvail = fp(3) })
	al := monitorAlertsFromPoints("s", "n", rules, mem, now)
	if len(al) != 1 || al[0].Kind != "monitor_mem" || al[0].Level != "error" {
		t.Fatalf("mem = %+v", al)
	}
	// 10% avail -> warning.
	memWarn := pts(now, 5, 10*time.Second, func(_ int, p *monitorPoint) { p.memAvail = fp(10) })
	if al := monitorAlertsFromPoints("s", "n", rules, memWarn, now); len(al) != 1 || al[0].Level != "warn" {
		t.Fatalf("memWarn = %+v", al)
	}
	// Disk, inodes, io, load all breached -> five alerts.
	all := pts(now, 5, 10*time.Second, func(_ int, p *monitorPoint) {
		p.diskMax = fp(90)
		p.inodeMax = fp(96)
		p.ioMax = fp(90)
		p.loadPerThread = fp(3.5)
	})
	al = monitorAlertsFromPoints("s", "n", rules, all, now)
	kinds := map[string]string{}
	for _, a := range al {
		kinds[a.Kind] = a.Level
	}
	want := map[string]string{"monitor_disk": "warn", "monitor_inodes": "error", "monitor_io": "warn", "monitor_load": "error"}
	for k, lv := range want {
		if kinds[k] != lv {
			t.Errorf("%s level = %q want %q (all=%+v)", k, kinds[k], lv, al)
		}
	}

	// SMART failure and degraded RAID alert immediately on the latest sample.
	h := pts(now, 1, 10*time.Second, func(_ int, p *monitorPoint) {
		p.smartBad = true
		p.smartDetail = "/dev/sda FAILED"
		p.raidBad = true
		p.raidDetail = "md0 [U_]"
	})
	al = monitorAlertsFromPoints("s", "n", rules, h, now)
	if len(al) != 2 {
		t.Fatalf("health alerts = %+v", al)
	}
	for _, a := range al {
		if a.Level != "error" || (a.Kind != "monitor_smart" && a.Kind != "monitor_raid") {
			t.Errorf("bad health alert: %+v", a)
		}
	}
}
