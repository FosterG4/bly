# GBackup: Server Monitoring (Product Spec for AI Agents)

Companion to `BACKUPLY_MASTER_SPEC.md`. It adds hardware and system monitoring to the same dashboard, using the **same agent**. No second agent or extra install command.

## 1. Goal

For every server I can see its specifications, its current load and its history, and I get an alert before a problem breaks backups.

Monitoring is **read-only**. It must not change anything on the server.

## 2. What to collect

### Server specs (at enrollment, then once a day and on Refresh)
- Hostname, IP addresses, OS, kernel, virtualization type, control panel
- CPU model, sockets, cores, threads
- Total RAM and swap
- Disks: name, model, size, SSD/HDD (show "unknown" if a virtual disk hides it)
- Filesystems and mount points
- Network interfaces and link speed

### Live metrics

| Group | Metrics | Linux source |
|---|---|---|
| CPU | total and per-core usage, iowait, steal, load 1/5/15 | `/proc/stat`, `/proc/loadavg` |
| Memory | total, used, available, cache, swap usage and swap activity | `/proc/meminfo`, `/proc/vmstat` |
| Disk space | used, free, percent, inodes per mount | `statfs` |
| Disk I/O | read/write MB/s, IOPS, average latency, busy percent per disk | `/proc/diskstats` |
| Network | in/out MB/s, errors, drops | `/proc/net/dev` |
| System | uptime, process count, top 10 processes by CPU, RAM and I/O | `/proc` |
| Services | web, database, cron, control panel: running or stopped | `systemctl` |
| Disk health | SMART and RAID status, where available | `smartctl`, `/proc/mdstat` |

Use "available" memory for RAM alerts, not "free". If a value cannot be read, show "not available", never 0.

## 3. Collection and storage

- Sample every **10 seconds**, send in small batches. The interval is configurable.
- While I have a server page open, update every 2 to 3 seconds.
- If the hub is unreachable, the agent keeps up to 1 hour of samples in memory and sends them later.
- History: raw data 24 hours, 1-minute data 7 days, 15-minute data 90 days. Keep average and maximum.
- Use the existing PostgreSQL with time partitioning. Do not add a new database without asking me.
- Agent target: under 1% CPU and under 100 MB RAM on average.

## 4. Dashboard

- **Server list:** small CPU, RAM, disk and I/O indicators, sortable, so I find the busiest server fast.
- **Server page, new "Monitoring" tab:** spec card, current values, charts for 1h, 24h, 7d and 90d, filesystem table, top processes, services.
- **Backup overlay:** mark backup and restore tasks on the charts, so I see how much load each one causes.

## 5. Alerts (defaults, editable globally and per server)

| Alert | Warning | Critical | Must last |
|---|---|---|---|
| CPU usage | 85% | 95% | 10 min |
| Available RAM below | 15% | 5% | 5 min |
| Disk space or inodes used | 85% | 95% | 5 min |
| Disk busy | 85% | 95% | 10 min |
| Load per CPU thread | 1.5 | 3 | 10 min |
| Service stopped | | yes | 1 min |
| SMART or RAID problem | | yes | at once |

- One notification when a problem starts, one when it is resolved.
- I can mute a server for a chosen time.
- Use the same notification channels as the backup alerts.

## 6. Extras (later)

- Disk full forecast ("full in about 12 days").
- Warning before a backup if free space is probably too small.
- Suggest a quieter time for backup schedules, based on load history.

## 7. Done when

- [ ] Specs and metrics appear within 1 minute after installing the agent.
- [ ] CPU, RAM, disk and network values are close to what `top`, `free`, `df` and `iostat` show on the same server.
- [ ] A test load raises an alert, and it resolves when the load stops.
- [ ] History is still there after the hub restarts.
- [ ] The agent stays within its CPU and RAM target.
