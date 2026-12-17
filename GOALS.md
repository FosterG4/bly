# GBackup goals (work in this order)

Read `AGENTS.md` first. Work on one goal at a time; each phase must work on the real test server before the next one starts.

## Goal 1 — Backuply control (master console)

Spec: `BACKUPLY_MASTER_SPEC.md`.

Anything the Backuply admin panel can do on one server must be doable from this dashboard for any server, without
logging in to that server. Build order: capability check (`docs/backuply-capabilities.md`) -> add server (one install
command) -> read everything (overview, users, jobs, destinations, backups, tasks, settings, logs) -> backup
(destinations, jobs, backup now, live tasks) -> restore and download -> settings, filters, maintenance actions ->
alerts, roles, 2FA, audit.

## Goal 2 — Server monitoring

Spec: `SERVER_MONITORING_SPEC.md`.

Specs at enrollment then daily/Refresh, live metrics every 10 s (buffered up to 1 h when the hub is unreachable),
history in time-partitioned PostgreSQL (raw 24 h, 1-minute 7 d, 15-minute 90 d with average and maximum), Monitoring
tab with 1h/24h/7d/90d charts and backup/restore overlay, CPU/RAM/disk/IO indicators in the server list, threshold
alerts (CPU, available RAM, disk space/inodes, disk busy, load per thread, SMART/RAID), mute, same notification
channels. Read-only. Disk-full forecast, pre-backup space check and quiet-time suggestions come later.

## Goal 3 — Service and failure monitoring

Spec: `SERVICE_HEALTH_SPEC.md`. Companion to the first two; for service checks it replaces the "Service stopped" row
and the Services row in the monitoring spec.

Checks every 30 s: agent heartbeat, unexpected reboot, OOM kills, read-only filesystem, disk I/O errors; web
(Apache/LiteSpeed/Nginx, PHP-FPM), database (MySQL/MariaDB, PostgreSQL), mail, DNS, FTP, SSH, control panel, Backuply
(cron entry, task DB, licence, destinations, stuck tasks, log errors); ports, HTTP status and SSL expiry checked from
the hub. Incidents (OK/Warning/Down/Unknown, open after 2 failed checks, close after 2 good checks, start/end/duration,
last 50 log lines, flapping, maintenance mode), Home open incidents, Services tab, Incidents page, notify on open and
resolve (repeat critical every 30 min until acknowledged), allowlisted restart action (admin only, audited, auto-restart
off by default). Provide a health URL for external uptime checkers.
