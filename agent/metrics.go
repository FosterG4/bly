package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gbackup/gbackup/proto"
)

// Monitoring is read-only: every collector below only reads /proc, /sys,
// /etc and statfs, plus `systemctl is-active` / `smartctl -H` (read-only).
// Nothing on the server is changed.

type cpuTimes struct {
	total, idle, iowait, steal uint64
}

type diskIOStat struct {
	reads, sectorsRead, timeReading  uint64
	writes, sectorsWritten, timeWrit uint64
	timeIO                           uint64
}

type netStat struct {
	rxBytes, txBytes   uint64
	rxErrors, txErrors uint64
	rxDrops, txDrops   uint64
}

// MetricsCollector samples Linux live metrics and server specs. It keeps the
// previous counters to compute rates; all parsing is pure for tests.
type MetricsCollector struct {
	mu sync.Mutex

	prevAt     time.Time
	prevCPU    map[string]cpuTimes
	prevDiskIO map[string]diskIOStat
	prevNet    map[string]netStat
	prevProcs  map[int]procInfo

	svc     []proto.ServiceState
	svcAt   time.Time
	_smart  []proto.SMARTSample
	smartAt time.Time
}

// NewMetricsCollector returns a collector; call Prime once before Sample so
// the first sample already carries 10-second rates.
func newMetricsCollector() *MetricsCollector {
	return &MetricsCollector{
		prevCPU:    map[string]cpuTimes{},
		prevDiskIO: map[string]diskIOStat{},
		prevNet:    map[string]netStat{},
		prevProcs:  map[int]procInfo{},
	}
}

func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// ---------- pure parsers (unit tested) ----------

func parseMeminfo(text string) (total, avail, cache, swapTotal, swapFree uint64, ok bool) {
	vals := map[string]uint64{}
	for _, line := range strings.Split(text, "\n") {
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		key := line[:i]
		fields := strings.Fields(line[i+1:])
		if len(fields) == 0 {
			continue
		}
		n, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		vals[key] = n * 1024 // /proc/meminfo is in kB
	}
	total, ok = vals["MemTotal"]
	if !ok || total == 0 {
		return 0, 0, 0, 0, 0, false
	}
	avail, hasAvail := vals["MemAvailable"]
	if !hasAvail {
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	cache = vals["Buffers"] + vals["Cached"] + vals["SReclaimable"]
	swapTotal = vals["SwapTotal"]
	swapFree = vals["SwapFree"]
	return total, avail, cache, swapTotal, swapFree, true
}

func parseCPUStatLine(fields []string) cpuTimes {
	// fields: user nice system idle iowait irq softirq steal [guest guest_nice]
	var v [8]uint64
	for i := 0; i < len(fields) && i < 8; i++ {
		v[i], _ = strconv.ParseUint(fields[i], 10, 64)
	}
	var t cpuTimes
	t.idle = v[3]
	t.iowait = v[4]
	t.steal = v[7]
	t.total = v[0] + v[1] + v[2] + v[3] + v[4] + v[5] + v[6] + v[7]
	return t
}

func parseProcStat(text string) (map[string]cpuTimes, error) {
	out := map[string]cpuTimes{}
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		if f[0] != "cpu" {
			if len(f[0]) < 4 || !strings.HasPrefix(f[0], "cpu") {
				continue
			}
			if _, err := strconv.Atoi(f[0][3:]); err != nil {
				continue
			}
		}
		out[f[0]] = parseCPUStatLine(f[1:])
	}
	if _, ok := out["cpu"]; !ok {
		return nil, errors.New("no aggregate cpu line")
	}
	return out, nil
}

func parseLoadavg(text string) (l1, l5, l15 float64, procs int) {
	f := strings.Fields(text)
	if len(f) >= 3 {
		l1, _ = strconv.ParseFloat(f[0], 64)
		l5, _ = strconv.ParseFloat(f[1], 64)
		l15, _ = strconv.ParseFloat(f[2], 64)
	}
	if len(f) >= 4 {
		if parts := strings.SplitN(f[3], "/", 2); len(parts) == 2 {
			procs, _ = strconv.Atoi(parts[1])
		}
	}
	return
}

func isPhysicalDisk(name string) bool {
	if strings.HasPrefix(name, "nvme") {
		rest := strings.TrimPrefix(name, "nvme")
		// nvme0n1 yes, nvme0n1p1 no
		return !strings.Contains(rest, "p") || strings.LastIndex(rest, "p") < strings.Index(rest, "n")
	}
	for _, p := range []string{"sd", "vd", "xvd", "hd"} {
		if strings.HasPrefix(name, p) {
			rest := name[len(p):]
			if rest == "" {
				return false
			}
			for _, c := range rest {
				if c < 'a' || c > 'z' {
					return false
				}
			}
			return true
		}
	}
	return false
}

func parseDiskstats(text string) map[string]diskIOStat {
	out := map[string]diskIOStat{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 14 {
			continue
		}
		name := f[2]
		if !isPhysicalDisk(name) {
			continue
		}
		p := func(i int) uint64 { n, _ := strconv.ParseUint(f[i], 10, 64); return n }
		out[name] = diskIOStat{
			reads: p(3), sectorsRead: p(5), timeReading: p(6),
			writes: p(7), sectorsWritten: p(9), timeWrit: p(10),
			timeIO: p(12),
		}
	}
	return out
}

func parseNetDev(text string) map[string]netStat {
	out := map[string]netStat{}
	for _, line := range strings.Split(text, "\n") {
		i := strings.IndexByte(line, ':')
		if i <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:i])
		if name == "lo" || name == "Inter-|" || name == "face" || strings.ContainsAny(name, "| ") {
			continue
		}
		f := strings.Fields(line[i+1:])
		if len(f) < 12 {
			continue
		}
		p := func(i int) uint64 { n, _ := strconv.ParseUint(f[i], 10, 64); return n }
		out[name] = netStat{
			rxBytes: p(0), rxErrors: p(2), rxDrops: p(3),
			txBytes: p(8), txErrors: p(10), txDrops: p(11),
		}
	}
	return out
}

func parseVMStat(text string) (swapIn, swapOut uint64) {
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		switch f[0] {
		case "pswpin":
			n, _ := strconv.ParseUint(f[1], 10, 64)
			swapIn = n * 4096
		case "pswpout":
			n, _ := strconv.ParseUint(f[1], 10, 64)
			swapOut = n * 4096
		}
	}
	return
}

type mountEntry struct {
	device, mount, fstype string
}

var localFSTypes = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true,
	"zfs": true, "jfs": true, "reiserfs": true, "f2fs": true, "vfat": true,
}

func parseMounts(text string) []mountEntry {
	var out []mountEntry
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		dev, mount, fs := f[0], f[1], f[2]
		if !localFSTypes[fs] || !strings.HasPrefix(dev, "/") || seen[mount] {
			continue
		}
		seen[mount] = true
		out = append(out, mountEntry{device: dev, mount: mount, fstype: fs})
	}
	return out
}

func parseMdstat(text string) *proto.RAIDState {
	var lines []string
	degraded := false
	for _, line := range strings.Split(text, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "Personalities") || strings.HasPrefix(l, "unused devices") {
			continue
		}
		lines = append(lines, l)
		if strings.Contains(l, "_") || strings.Contains(l, "faulty") || strings.Contains(l, "inactive") {
			degraded = true
		}
	}
	if len(lines) == 0 {
		return &proto.RAIDState{Present: false}
	}
	detail := strings.Join(lines, "\n")
	if len(detail) > 800 {
		detail = detail[:800]
	}
	return &proto.RAIDState{Present: true, Degraded: degraded, Detail: detail}
}

func parseSmartctlHealth(out string, err error) *bool {
	low := strings.ToUpper(out)
	switch {
	case strings.Contains(low, "OVERALL-HEALTH SELF-ASSESSMENT TEST RESULT: PASSED"):
		v := true
		return &v
	case strings.Contains(low, "OVERALL-HEALTH SELF-ASSESSMENT TEST RESULT: FAILED"):
		v := false
		return &v
	case err != nil:
		return nil
	}
	return nil
}

func smartDetail(out string) string {
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		if strings.Contains(l, "overall-health") || strings.Contains(l, "SMART support is") {
			if len(l) > 160 {
				l = l[:160]
			}
			return l
		}
	}
	return ""
}

func procComm(stat string) string {
	open := strings.IndexByte(stat, '(')
	close := strings.LastIndexByte(stat, ')')
	if open < 0 || close <= open || close > len(stat) {
		return ""
	}
	return stat[open+1 : close]
}

// procStatFields returns the numeric fields after "(comm) " for a /proc/pid/stat line.
func procStatFields(stat string) []string {
	close := strings.LastIndexByte(stat, ')')
	if close < 0 || close+1 >= len(stat) {
		return nil
	}
	return strings.Fields(stat[close+1:])
}

// ---------- collection ----------

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return round2(v)
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// Prime seeds the previous counters (used for rate calculation).
func (c *MetricsCollector) Prime() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.prevAt = time.Now()
	c.prevCPU, _ = parseProcStat(readText("/proc/stat"))
	c.prevDiskIO = parseDiskstats(readText("/proc/diskstats"))
	c.prevNet = parseNetDev(readText("/proc/net/dev"))
	c.prevProcs = scanProcs(0)
}

// Sample returns one live metrics sample. Rates are computed from the previous
// call (10 s interval); counters that cannot be read are left empty, never 0.
func (c *MetricsCollector) Sample(ctx context.Context, now time.Time) (proto.MetricSample, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := proto.MetricSample{At: now}
	dt := now.Sub(c.prevAt).Seconds()
	if dt <= 0 || dt > 120 {
		dt = 10
	}
	c.prevAt = now

	// CPU
	cpuNow, err := parseProcStat(readText("/proc/stat"))
	if err != nil {
		return s, err
	}
	if prev, ok := c.prevCPU["cpu"]; ok {
		d := cpuNow["cpu"].total - prev.total
		if d > 0 {
			s.CPU.UsagePct = clampPct(100 * float64(d-(cpuNow["cpu"].idle-prev.idle)) / float64(d))
			s.CPU.IowaitPct = clampPct(100 * float64(cpuNow["cpu"].iowait-prev.iowait) / float64(d))
			s.CPU.StealPct = clampPct(100 * float64(cpuNow["cpu"].steal-prev.steal) / float64(d))
		}
	}
	var coreNames []string
	for k := range cpuNow {
		if k != "cpu" {
			coreNames = append(coreNames, k)
		}
	}
	sort.Strings(coreNames)
	for _, k := range coreNames {
		if prev, ok := c.prevCPU[k]; ok {
			d := cpuNow[k].total - prev.total
			if d > 0 {
				s.CPU.PerCore = append(s.CPU.PerCore, clampPct(100*float64(d-(cpuNow[k].idle-prev.idle))/float64(d)))
			}
		}
	}
	c.prevCPU = cpuNow
	s.CPU.Load1, s.CPU.Load5, s.CPU.Load15, s.CPU.Procs = parseLoadavg(readText("/proc/loadavg"))

	// Memory
	if total, avail, cache, swapTotal, swapFree, ok := parseMeminfo(readText("/proc/meminfo")); ok {
		s.Mem.TotalBytes = total
		s.Mem.AvailableBytes = avail
		if total > avail {
			s.Mem.UsedBytes = total - avail
		}
		s.Mem.CacheBytes = cache
		s.Mem.SwapTotalBytes = swapTotal
		if swapTotal > swapFree {
			s.Mem.SwapUsedBytes = swapTotal - swapFree
		}
		s.Mem.SwapInBytes, s.Mem.SwapOutBytes = parseVMStat(readText("/proc/vmstat"))
	}
	// Disk space (statfs on local mounts)
	for _, m := range parseMounts(readText("/proc/mounts")) {
		total, free, files, ffree, ok := statfsInfo(m.mount)
		if !ok || total == 0 {
			continue
		}
		used := total - free
		u := proto.FilesystemUse{
			Device: m.device, Mountpoint: m.mount, FSType: m.fstype,
			TotalBytes: total, UsedBytes: used, FreeBytes: free,
		}
		if total > 0 {
			u.UsedPct = clampPct(100 * float64(used) / float64(total))
		}
		if files > 0 {
			u.InodesTotal = files
			u.InodesUsed = files - ffree
			u.InodesPct = clampPct(100 * float64(files-ffree) / float64(files))
			u.InodesValid = true
		}
		s.Disks = append(s.Disks, u)
	}

	// Disk I/O rates
	ioNow := parseDiskstats(readText("/proc/diskstats"))
	for name, cur := range ioNow {
		prev, ok := c.prevDiskIO[name]
		if !ok {
			continue
		}
		dIOs := float64((cur.reads - prev.reads) + (cur.writes - prev.writes))
		busy := clampPct(float64(cur.timeIO-prev.timeIO) / (dt * 1000) * 100)
		lat := 0.0
		if dIOs > 0 {
			lat = round2(float64(cur.timeIO-prev.timeIO) / dIOs)
		}
		s.IO = append(s.IO, proto.DiskIOSample{
			Device:    name,
			ReadBps:   round2(float64((cur.sectorsRead-prev.sectorsRead)*512) / dt),
			WriteBps:  round2(float64((cur.sectorsWritten-prev.sectorsWritten)*512) / dt),
			ReadIOPS:  round2(float64(cur.reads-prev.reads) / dt),
			WriteIOPS: round2(float64(cur.writes-prev.writes) / dt),
			LatencyMs: lat,
			BusyPct:   busy,
		})
	}
	c.prevDiskIO = ioNow
	sort.Slice(s.IO, func(i, j int) bool { return s.IO[i].Device < s.IO[j].Device })

	// Network
	netNow := parseNetDev(readText("/proc/net/dev"))
	for name, cur := range netNow {
		prev, ok := c.prevNet[name]
		if !ok {
			continue
		}
		s.Net = append(s.Net, proto.NetSample{
			Device:   name,
			RxBps:    round2(float64(cur.rxBytes-prev.rxBytes) / dt),
			TxBps:    round2(float64(cur.txBytes-prev.txBytes) / dt),
			RxErrors: cur.rxErrors, TxErrors: cur.txErrors,
			RxDrops: cur.rxDrops, TxDrops: cur.txDrops,
		})
	}
	c.prevNet = netNow
	sort.Slice(s.Net, func(i, j int) bool { return s.Net[i].Device < s.Net[j].Device })

	if up := readText("/proc/uptime"); up != "" {
		if f := strings.Fields(up); len(f) > 0 {
			s.UptimeSec, _ = strconv.ParseFloat(f[0], 64)
		}
	}

	// Process table: top CPU / RAM / I/O (read /proc/<pid>/...)
	procsNow := scanProcs(s.Mem.TotalBytes)
	type prow struct {
		name  string
		pid   int
		cpu   float64
		mem   float64
		rss   uint64
		ioBps float64
	}
	rows := make([]prow, 0, len(procsNow))
	for pid, cur := range procsNow {
		prev := c.prevProcs[pid]
		cpuPct := 0.0
		if prev.ticks > 0 && cur.ticks >= prev.ticks {
			cpuPct = round2(float64(cur.ticks-prev.ticks) / 100 / dt * 100)
		}
		ioBps := 0.0
		if prev.io > 0 && cur.io >= prev.io {
			ioBps = round2(float64(cur.io-prev.io) / dt)
		}
		memPct := 0.0
		if s.Mem.TotalBytes > 0 {
			memPct = round2(float64(cur.rss) / float64(s.Mem.TotalBytes) * 100)
		}
		rows = append(rows, prow{name: cur.name, pid: pid, cpu: cpuPct, mem: memPct, rss: cur.rss, ioBps: ioBps})
	}
	c.prevProcs = procsNow
	s.CPU.Procs = len(procsNow)
	top := func(less func(a, b prow) bool) []proto.ProcSample {
		cp := append([]prow(nil), rows...)
		sort.Slice(cp, func(i, j int) bool { return less(cp[i], cp[j]) })
		if len(cp) > 10 {
			cp = cp[:10]
		}
		out := make([]proto.ProcSample, 0, len(cp))
		for _, p := range cp {
			out = append(out, proto.ProcSample{PID: p.pid, Name: p.name, CPUPct: p.cpu, MemPct: p.mem, RSSBytes: p.rss, IOBps: p.ioBps})
		}
		return out
	}
	s.TopCPU = top(func(a, b prow) bool { return a.cpu > b.cpu })
	s.TopMem = top(func(a, b prow) bool { return a.rss > b.rss })
	s.TopIO = top(func(a, b prow) bool { return a.ioBps > b.ioBps })

	// Services (cached 30 s; one systemctl call checks every candidate)
	if len(c.svc) == 0 || now.Sub(c.svcAt) >= 30*time.Second {
		c.svc = collectServiceStates(ctx)
		c.svcAt = now
	}
	s.Services = append([]proto.ServiceState(nil), c.svc...)

	// Disk health: RAID every sample (file read); SMART cached 10 minutes.
	health := &proto.DiskHealth{RAID: parseMdstat(readText("/proc/mdstat"))}
	if c._smart == nil || now.Sub(c.smartAt) >= 10*time.Minute {
		c._smart = collectSMART(ctx)
		c.smartAt = now
	}
	health.SMART = append([]proto.SMARTSample(nil), c._smart...)
	if len(health.SMART) > 0 || (health.RAID != nil && health.RAID.Present) {
		s.Health = health
	}
	return s, nil
}

type procInfo struct {
	name  string
	ticks uint64
	rss   uint64
	io    uint64
}

func scanProcs(memTotal uint64) map[int]procInfo {
	out := map[int]procInfo{}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		stat := readText(filepath.Join("/proc", e.Name(), "stat"))
		if stat == "" {
			continue
		}
		name := procComm(stat)
		f := procStatFields(stat)
		if len(f) < 13 {
			continue
		}
		ut, _ := strconv.ParseUint(f[11], 10, 64)
		st, _ := strconv.ParseUint(f[12], 10, 64)
		var rss uint64
		for _, line := range strings.Split(readText(filepath.Join("/proc", e.Name(), "status")), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				g := strings.Fields(line)
				if len(g) >= 2 {
					kb, _ := strconv.ParseUint(g[1], 10, 64)
					rss = kb * 1024
				}
				break
			}
		}
		var ioBytes uint64
		for _, line := range strings.Split(readText(filepath.Join("/proc", e.Name(), "io")), "\n") {
			g := strings.Fields(line)
			if len(g) != 2 {
				continue
			}
			if g[0] == "read_bytes" || g[0] == "write_bytes" {
				n, _ := strconv.ParseUint(g[1], 10, 64)
				ioBytes += n
			}
		}
		out[pid] = procInfo{name: name, ticks: ut + st, rss: rss, io: ioBytes}
	}
	return out
}

var serviceGroups = []struct{ group, name string }{
	{"web", "httpd"}, {"web", "apache2"}, {"web", "lsws"}, {"web", "nginx"},
	{"php", "php-fpm"},
	{"database", "mysqld"}, {"database", "mariadb"}, {"database", "postgresql"},
	{"mail", "dovecot"}, {"mail", "exim"}, {"mail", "postfix"},
	{"ftp", "pure-ftpd"}, {"ftp", "proftpd"}, {"ftp", "vsftpd"},
	{"dns", "named"}, {"dns", "bind9"},
	{"panel", "cpanel"}, {"panel", "directadmin"}, {"panel", "webuzo"},
	{"system", "sshd"}, {"system", "crond"}, {"system", "cron"},
}

func collectServiceStates(ctx context.Context) []proto.ServiceState {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil
	}
	names := make([]string, 0, len(serviceGroups))
	groupOf := map[string]string{}
	for _, g := range serviceGroups {
		names = append(names, g.name)
		if groupOf[g.name] == "" {
			groupOf[g.name] = g.group
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// One call for every candidate unit: read-only properties.
	cmd := exec.CommandContext(cctx, "systemctl", append([]string{"show", "--property=Id,LoadState,ActiveState,SubState,NRestarts,ActiveEnterTimestamp", "--"}, names...)...)
	out, _ := cmd.Output()
	var res []proto.ServiceState
	// Output is key=value blocks separated by a blank line, in the order asked.
	blocks := strings.Split(strings.TrimSpace(string(out)), "\n\n")
	for _, b := range blocks {
		kv := map[string]string{}
		for _, line := range strings.Split(b, "\n") {
			k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
			if ok {
				kv[k] = v
			}
		}
		id := strings.TrimSuffix(kv["Id"], ".service")
		if id == "" || kv["LoadState"] == "" || kv["LoadState"] == "not-found" {
			continue
		}
		st := kv["ActiveState"]
		if st == "" {
			continue
		}
		n := 0
		if v, err := strconv.Atoi(kv["NRestarts"]); err == nil && v >= 0 {
			n = v
		}
		since := ""
		if ts := strings.TrimSpace(kv["ActiveEnterTimestamp"]); ts != "" && ts != "n/a" {
			if t, err := time.Parse("Mon 2006-01-02 15:04:05 MST", ts); err == nil {
				since = t.UTC().Format(time.RFC3339)
			}
		}
		res = append(res, proto.ServiceState{
			Name: id, Group: groupOf[id], Active: st == "active", Status: st,
			SubState: kv["SubState"], Restarts: n, ActiveSince: since,
		})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res
}

func collectSMART(ctx context.Context) []proto.SMARTSample {
	bin, err := exec.LookPath("smartctl")
	if err != nil {
		return nil
	}
	var samples []proto.SMARTSample
	entries, err := os.ReadDir("/sys/block")
	if err != nil {
		return nil
	}
	for _, e := range entries {
		name := e.Name()
		if !isPhysicalDisk(name) {
			continue
		}
		dev := "/dev/" + name
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		out, err := exec.CommandContext(cctx, bin, "-H", dev).CombinedOutput()
		cancel()
		passed := parseSmartctlHealth(string(out), err)
		detail := smartDetail(string(out))
		if passed == nil && detail == "" {
			continue
		}
		samples = append(samples, proto.SMARTSample{Device: dev, Passed: passed, Detail: detail})
	}
	return samples
}

// ---------- server specs ----------

// CollectSpecs reads hardware/software specs (read-only). Called at start and
// then once a day.
func (c *MetricsCollector) CollectSpecs(ctx context.Context, now time.Time) proto.ServerSpecs {
	sp := proto.ServerSpecs{CollectedAt: now}
	sp.Hostname, _ = os.Hostname()
	if ifaces, err := net.Interfaces(); err == nil {
		for _, ifc := range ifaces {
			if ifc.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := ifc.Addrs()
			for _, a := range addrs {
				ip, _, err := net.ParseCIDR(a.String())
				if err == nil && ip != nil {
					sp.IPs = append(sp.IPs, ip.String())
				}
			}
		}
	}
	for _, line := range strings.Split(readText("/etc/os-release"), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			sp.OS = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"")
		}
	}
	if uts, err := unameRelease(); err == nil {
		sp.Kernel = uts
	}
	sp.Virt = detectVirt(ctx)
	sp.Panel = detectPanel()

	// CPU
	var sockets = map[string]bool{}
	var physID, coresPerSock, threads string
	for _, line := range strings.Split(readText("/proc/cpuinfo"), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		switch k {
		case "processor":
			sp.Threads++
		case "model name":
			if sp.CPUModel == "" {
				sp.CPUModel = v
			}
		case "physical id":
			sockets[v] = true
		case "cpu cores":
			coresPerSock = v
		}
		_ = physID
		_ = threads
	}
	sp.Sockets = len(sockets)
	if sp.Sockets == 0 && sp.Threads > 0 {
		sp.Sockets = 1
	}
	if n, err := strconv.Atoi(coresPerSock); err == nil && n > 0 {
		sp.Cores = n * sp.Sockets
	} else if sp.Sockets > 0 {
		sp.Cores = sp.Threads / sp.Sockets
	}
	if sp.Cores == 0 {
		sp.Cores = sp.Threads
	}
	if total, _, _, swapTotal, _, ok := parseMeminfo(readText("/proc/meminfo")); ok {
		sp.MemTotal = total
		sp.SwapTotal = swapTotal
	}

	// Disks from /sys/block
	if entries, err := os.ReadDir("/sys/block"); err == nil {
		for _, e := range entries {
			name := e.Name()
			if strings.HasPrefix(name, "loop") || strings.HasPrefix(name, "ram") || strings.HasPrefix(name, "zram") || strings.HasPrefix(name, "sr") || strings.HasPrefix(name, "md") || strings.HasPrefix(name, "dm-") {
				continue
			}
			base := filepath.Join("/sys/block", name)
			sizeSectors, _ := strconv.ParseUint(strings.TrimSpace(readText(filepath.Join(base, "size"))), 10, 64)
			model := strings.TrimSpace(readText(filepath.Join(base, "device", "model")))
			if model == "" {
				model = strings.TrimSpace(readText(filepath.Join(base, "device", "name")))
			}
			rota := strings.TrimSpace(readText(filepath.Join(base, "queue", "rotational")))
			media := "unknown"
			lowModel := strings.ToLower(model)
			virtualModel := false
			for _, vm := range []string{"qemu", "vmware", "virtual", "vbox", "xen", "google", "amazon", "microsoft"} {
				if strings.Contains(lowModel, vm) {
					virtualModel = true
					break
				}
			}
			if !virtualModel && (rota == "0" || rota == "1") {
				if rota == "0" {
					media = "ssd"
				} else {
					media = "hdd"
				}
			}
			sp.Disks = append(sp.Disks, proto.DiskSpec{Name: name, Model: model, SizeBytes: sizeSectors * 512, Media: media})
		}
		sort.Slice(sp.Disks, func(i, j int) bool { return sp.Disks[i].Name < sp.Disks[j].Name })
	}

	// Filesystems
	for _, m := range parseMounts(readText("/proc/mounts")) {
		total, _, _, _, ok := statfsInfo(m.mount)
		if !ok {
			continue
		}
		sp.Filesystems = append(sp.Filesystems, proto.FilesystemSpec{Device: m.device, Mountpoint: m.mount, FSType: m.fstype, SizeBytes: total})
	}

	// NICs
	if entries, err := os.ReadDir("/sys/class/net"); err == nil {
		for _, e := range entries {
			name := e.Name()
			if name == "lo" {
				continue
			}
			speed := 0
			if v := strings.TrimSpace(readText(filepath.Join("/sys/class/net", name, "speed"))); v != "" {
				if n, err := strconv.Atoi(v); err == nil && n > 0 {
					speed = n
				}
			}
			sp.NICs = append(sp.NICs, proto.NICSpec{Name: name, SpeedMbps: speed})
		}
		sort.Slice(sp.NICs, func(i, j int) bool { return sp.NICs[i].Name < sp.NICs[j].Name })
	}
	return sp
}

func detectVirt(ctx context.Context) string {
	if out, err := exec.CommandContext(ctx, "systemd-detect-virt").Output(); err == nil {
		v := strings.TrimSpace(string(out))
		if v != "" {
			return v
		}
	}
	if readText("/sys/hypervisor/type") != "" {
		return strings.TrimSpace(readText("/sys/hypervisor/type"))
	}
	if strings.Contains(readText("/proc/cpuinfo"), "hypervisor") {
		return "unknown-hypervisor"
	}
	return "none"
}

func detectPanel() string {
	for _, p := range []struct{ name, path string }{
		{"cpanel", "/usr/local/cpanel"}, {"directadmin", "/usr/local/directadmin"}, {"webuzo", "/usr/local/webuzo"},
	} {
		if st, err := os.Stat(p.path); err == nil && st.IsDir() {
			return p.name
		}
	}
	return ""
}

// MarshalSpecs is a small helper for tests/logging.
func marshalSpecs(sp proto.ServerSpecs) string {
	b, _ := json.Marshal(sp)
	return string(b)
}
