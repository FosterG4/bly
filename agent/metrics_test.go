package main

import (
	"strings"
	"testing"

	"github.com/gbackup/gbackup/proto"
)

func TestParseMeminfoAndCSV(t *testing.T) {
	text := "MemTotal:        8388608 kB\nMemFree:          500000 kB\nMemAvailable:    6800000 kB\nBuffers:          100000 kB\nCached:          5000000 kB\nSwapTotal:       1048576 kB\nSwapFree:         500000 kB\n"
	total, avail, cache, swapTotal, swapFree, ok := parseMeminfo(text)
	if !ok || total != 8388608*1024 || avail != 6800000*1024 || swapTotal != 1048576*1024 || swapFree != 500000*1024 {
		t.Fatalf("parseMeminfo = %d %d %d %d %d %v", total, avail, cache, swapTotal, swapFree, ok)
	}
	if _, _, _, _, _, ok := parseMeminfo("MemFree: 1 kB\n"); ok {
		t.Fatal("missing MemTotal must not be ok")
	}
}

func TestParseProcStatAndCPU(t *testing.T) {
	text := "cpu  100 0 50 800 10 0 0 5 0 0\ncpu0 60 0 30 400 5 0 0 2 0 0\ncpu1 40 0 20 400 5 0 0 3 0 0\nintr 123\n"
	cp, err := parseProcStat(text)
	if err != nil {
		t.Fatal(err)
	}
	c := cp["cpu"]
	if c.total != 965 || c.idle != 800 || c.iowait != 10 || c.steal != 5 {
		t.Fatalf("cpu = %+v", c)
	}
	if _, ok := cp["cpu0"]; !ok {
		t.Fatal("cpu0 missing")
	}
	if _, ok := cp["intr"]; ok {
		t.Fatal("intr must not be parsed as cpu")
	}
	if _, err := parseProcStat("nothing"); err == nil {
		t.Fatal("missing cpu line must error")
	}
}

func TestParseDiskstatsNetDev(t *testing.T) {
	disk := "   8       0 sda 106243 11987 12676422 31441 281953 825659 49624351 333808 0 138233 369713 1983 0 0 0 0 0 0\n" +
		"   8       1 sda1 1 2 3 4 5 6 7 8 0 9 10 11\n" +
		"   7       0 loop0 380 119 5822 25 34726 11655 1682596 17779 0 8256 20327 2512\n" +
		" 259       0 nvme0n1 10 0 2048 5 20 0 4096 10 0 30 15 0\n" +
		" 259       1 nvme0n1p1 1 0 100 1 2 0 200 2 0 3 4 0\n"
	io := parseDiskstats(disk)
	if _, ok := io["sda1"]; ok {
		t.Fatal("partition sda1 must be skipped")
	}
	if _, ok := io["loop0"]; ok {
		t.Fatal("loop0 must be skipped")
	}
	sda, ok := io["sda"]
	if !ok || sda.reads != 106243 || sda.sectorsRead != 12676422 || sda.writes != 281953 || sda.sectorsWritten != 49624351 || sda.timeIO != 138233 {
		t.Fatalf("sda = %+v ok=%v", sda, ok)
	}
	if _, ok := io["nvme0n1"]; !ok {
		t.Fatal("nvme0n1 must be included")
	}
	if _, ok := io["nvme0n1p1"]; ok {
		t.Fatal("nvme0n1p1 partition must be skipped")
	}

	net := "Inter-|   Receive |  Transmit\n face |bytes packets errs drop fifo frame compressed multicast|bytes packets errs drop fifo colls carrier compressed\n  lo: 1 2 3 4 0 0 0 0 1 2 3 4 0 0 0 0\n  eth0: 1817371214 669466 2 3 0 0 0 0 176274936 531311 4 5 0 0 0 0\n"
	n := parseNetDev(net)
	if _, ok := n["lo"]; ok {
		t.Fatal("lo must be skipped")
	}
	e, ok := n["eth0"]
	if !ok || e.rxBytes != 1817371214 || e.txBytes != 176274936 || e.rxErrors != 2 || e.rxDrops != 3 || e.txErrors != 4 || e.txDrops != 5 {
		t.Fatalf("eth0 = %+v", e)
	}
}

func TestParseMdstatSMARTAndProc(t *testing.T) {
	md := parseMdstat("Personalities : [raid1]\nmd0 : active (auto-read-only) raid1 sda1[0] sdb1[1]\n      1000000 blocks super 1.2 [2/2] [UU]\nunused devices: <none>\n")
	if !md.Present || md.Degraded {
		t.Fatalf("clean raid = %+v", md)
	}
	md2 := parseMdstat("Personalities : [raid1]\nmd0 : active raid1 sda1[0] sdb1[1](F)\n      1000000 blocks [2/1] [U_]\n")
	if !md2.Present || !md2.Degraded {
		t.Fatalf("degraded raid = %+v", md2)
	}
	if p := parseMdstat("Personalities : \nunused devices: <none>\n"); p.Present {
		t.Fatal("no arrays must mean not present")
	}
	if v := parseSmartctlHealth("SMART overall-health self-assessment test result: PASSED", nil); v == nil || !*v {
		t.Fatal("PASSED not detected")
	}
	if v := parseSmartctlHealth("SMART overall-health self-assessment test result: FAILED!", nil); v == nil || *v {
		t.Fatal("FAILED not detected")
	}
	if v := parseSmartctlHealth("SMART support is: Unavailable", nil); v != nil {
		t.Fatal("unavailable smart must be nil")
	}
	stat := "1234 (my worker) S 1 1234 1234 0 -1 4194560 100 0 0 0 150 50 0 0 20 0 1 0 99\n"
	if procComm(stat) != "my worker" {
		t.Fatalf("comm = %q", procComm(stat))
	}
	f := procStatFields(stat)
	if len(f) < 13 || f[11] != "150" || f[12] != "50" {
		t.Fatalf("fields = %v", f)
	}
}

func TestCollectSampleHost(t *testing.T) {
	c := newMetricsCollector()
	if len(c.prevCPU) > 0 {
		t.Fatal("new collector must be empty")
	}
	// Only run the live sample check on Linux where /proc exists.
	if strings.Contains(strings.ToLower(readText("/proc/version")), "linux") == false && readText("/proc/stat") == "" {
		t.Skip("no /proc on this platform")
	}
	c.Prime()
	s, err := c.Sample(t.Context(), c.prevAt.Add(10e9))
	if err != nil {
		t.Fatalf("Sample: %v", err)
	}
	if s.Mem.TotalBytes == 0 || s.CPU.Load1 < 0 {
		t.Fatalf("unexpected sample: %+v", s)
	}
	var _ proto.MetricSample = s
}
