package proto

import "time"

// ServerSpecs is the hardware/software description collected at enrollment,
// once a day and on Refresh (monitoring spec §2).
type ServerSpecs struct {
	CollectedAt time.Time        `json:"collected_at"`
	Hostname    string           `json:"hostname,omitempty"`
	IPs         []string         `json:"ips,omitempty"`
	OS          string           `json:"os,omitempty"`
	Kernel      string           `json:"kernel,omitempty"`
	Virt        string           `json:"virt,omitempty"`
	Panel       string           `json:"panel,omitempty"`
	CPUModel    string           `json:"cpu_model,omitempty"`
	Sockets     int              `json:"sockets,omitempty"`
	Cores       int              `json:"cores,omitempty"`
	Threads     int              `json:"threads,omitempty"`
	MemTotal    uint64           `json:"mem_total_bytes,omitempty"`
	SwapTotal   uint64           `json:"swap_total_bytes,omitempty"`
	Disks       []DiskSpec       `json:"disks,omitempty"`
	Filesystems []FilesystemSpec `json:"filesystems,omitempty"`
	NICs        []NICSpec        `json:"nics,omitempty"`
}

type DiskSpec struct {
	Name      string `json:"name"`
	Model     string `json:"model,omitempty"`
	SizeBytes uint64 `json:"size_bytes,omitempty"`
	// Media is "ssd", "hdd" or "unknown" (virtual disks hide rotation).
	Media string `json:"media"`
}

type FilesystemSpec struct {
	Device     string `json:"device"`
	Mountpoint string `json:"mountpoint"`
	FSType     string `json:"fstype,omitempty"`
	SizeBytes  uint64 `json:"size_bytes,omitempty"`
}

type NICSpec struct {
	Name      string `json:"name"`
	SpeedMbps int    `json:"speed_mbps,omitempty"` // 0 = unknown
}

// MetricSample is one 10-second sample of live metrics (monitoring spec §2).
// Absent/omitted values mean "not available" (never a fake 0).
type MetricSample struct {
	At        time.Time       `json:"at"`
	CPU       CPUSample       `json:"cpu"`
	Mem       MemSample       `json:"mem"`
	Disks     []FilesystemUse `json:"disks,omitempty"`
	IO        []DiskIOSample  `json:"io,omitempty"`
	Net       []NetSample     `json:"net,omitempty"`
	UptimeSec float64         `json:"uptime_sec"`
	TopCPU    []ProcSample    `json:"top_cpu,omitempty"`
	TopMem    []ProcSample    `json:"top_mem,omitempty"`
	TopIO     []ProcSample    `json:"top_io,omitempty"`
	Services  []ServiceState  `json:"services,omitempty"`
	Health    *DiskHealth     `json:"health,omitempty"`
}

type CPUSample struct {
	UsagePct  float64   `json:"usage_pct"`
	IowaitPct float64   `json:"iowait_pct"`
	StealPct  float64   `json:"steal_pct"`
	PerCore   []float64 `json:"per_core,omitempty"`
	Load1     float64   `json:"load1"`
	Load5     float64   `json:"load5"`
	Load15    float64   `json:"load15"`
	Procs     int       `json:"procs"`
}

type MemSample struct {
	TotalBytes     uint64 `json:"total_bytes"`
	UsedBytes      uint64 `json:"used_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
	CacheBytes     uint64 `json:"cache_bytes"`
	SwapTotalBytes uint64 `json:"swap_total_bytes"`
	SwapUsedBytes  uint64 `json:"swap_used_bytes"`
	// SwapInBytes / SwapOutBytes are cumulative /proc/vmstat counters.
	SwapInBytes  uint64 `json:"swap_in_bytes"`
	SwapOutBytes uint64 `json:"swap_out_bytes"`
}

type FilesystemUse struct {
	Device      string  `json:"device"`
	Mountpoint  string  `json:"mountpoint"`
	FSType      string  `json:"fstype,omitempty"`
	TotalBytes  uint64  `json:"total_bytes"`
	UsedBytes   uint64  `json:"used_bytes"`
	FreeBytes   uint64  `json:"free_bytes"`
	UsedPct     float64 `json:"used_pct"`
	InodesTotal uint64  `json:"inodes_total,omitempty"`
	InodesUsed  uint64  `json:"inodes_used,omitempty"`
	InodesPct   float64 `json:"inodes_pct,omitempty"`
	InodesValid bool    `json:"inodes_valid,omitempty"`
}

type DiskIOSample struct {
	Device    string  `json:"device"`
	ReadBps   float64 `json:"read_bps"`
	WriteBps  float64 `json:"write_bps"`
	ReadIOPS  float64 `json:"read_iops"`
	WriteIOPS float64 `json:"write_iops"`
	LatencyMs float64 `json:"latency_ms"`
	BusyPct   float64 `json:"busy_pct"`
}

type NetSample struct {
	Device   string  `json:"device"`
	RxBps    float64 `json:"rx_bps"`
	TxBps    float64 `json:"tx_bps"`
	RxErrors uint64  `json:"rx_errors"`
	TxErrors uint64  `json:"tx_errors"`
	RxDrops  uint64  `json:"rx_drops"`
	TxDrops  uint64  `json:"tx_drops"`
}

type ProcSample struct {
	PID      int     `json:"pid"`
	Name     string  `json:"name"`
	CPUPct   float64 `json:"cpu_pct"`
	MemPct   float64 `json:"mem_pct,omitempty"`
	RSSBytes uint64  `json:"rss_bytes,omitempty"`
	IOBps    float64 `json:"io_bps,omitempty"`
}

type ServiceState struct {
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"`
	Active      bool   `json:"active"`
	Status      string `json:"status"`
	SubState    string `json:"sub_state,omitempty"`
	Restarts    int    `json:"restarts,omitempty"`
	ActiveSince string `json:"active_since,omitempty"`
}

type DiskHealth struct {
	SMART []SMARTSample `json:"smart,omitempty"`
	RAID  *RAIDState    `json:"raid,omitempty"`
}

type SMARTSample struct {
	Device string `json:"device"`
	Passed *bool  `json:"passed,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type RAIDState struct {
	Present  bool   `json:"present"`
	Degraded bool   `json:"degraded"`
	Detail   string `json:"detail,omitempty"`
}

// MetricsBatch is POSTed by the agent to /agent/v1/metrics. Samples are sent
// in small batches; while the hub is unreachable the agent keeps up to an
// hour (360 samples) in memory and resends them here.
type MetricsBatch struct {
	ProtocolVersion string         `json:"protocol_version"`
	AgentVersion    string         `json:"agent_version"`
	SentAt          time.Time      `json:"sent_at"`
	Specs           *ServerSpecs   `json:"specs,omitempty"`
	Samples         []MetricSample `json:"samples"`
}

type MetricsAck struct {
	Accepted int `json:"accepted"`
}
