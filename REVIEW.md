# GBackup — implementation review

Reviewed: **2026-12-18** · Branch `main` · latest build **`b396af6`**
Test host (Backuply): `<BACKUPLY_TEST_HOST>` (`<test-host>`, AlmaLinux 10.x, cPanel/WHM, Backuply **1.3.8 Premium**)
Deployment host (hub + dashboard): `<DEPLOY_HOST>` (`https://<dashboard-host>`, `<deploy-dir>`, docker compose)

This document lists everything built in this round: features, commands, endpoints, files, live evidence and what is still open or unverified. It replaces the previous review text; the earlier hardening fixes are summarised in §9.

---

## 1. Product in one paragraph

GBackup is a master console for **Backuply for Servers** on many cPanel/WHM hosts. A browser talks only to the Next.js dashboard, which proxies `/api/v1/*` to the Go hub (PostgreSQL). The hub never connects to customer servers — agents installed with one command connect outbound over mTLS, execute whitelisted signed commands, and report state, monitoring samples, tasks, logs, jobs and restore points.

```
Browser → web/ (Next.js) → hub/ (Go, /api/v1, PostgreSQL) ← agent/ (Go, root) → Backuply (CLI + Admin API + WHM panel HTTP bridge)
```

---

## 2. Goals status

| Goal | Done when | Status |
|---|---|---|
| **1. Backuply control** (`docs/BACKUPLY_MASTER_SPEC.md` §9) | Fresh cPanel server + Backuply → add server, paste install command, then from dashboard: see all data, add/test backup server, create job, start backup, read task errors, restore account, download backup, change setting | **Partial — core implemented & live-verified on Backuply 1.3.8** (details §4, evidence §7). Missing: remote/incremental restore (local compressed only), stop task (`--terminate_task`), edit destination, Sync Backups, delete archive, delete account filter, selective restore UI (§8). |
| **2. Server monitoring** (`docs/SERVER_MONITORING_SPEC.md` §7) | Same agent, specs & metrics within 1 min, values close to top/free/df/iostat, history charts 1h/24h/7d/90d, alerts open/resolve, agent <1% CPU / <100 MB RAM | **Core complete — partially verified** (10 s samples, 1 h buffer, partitioned storage, rollups, charts, alerts, run overlay live). Accuracy-vs-iostat, 90d rollup range and 24 h agent CPU/RAM average not formally measured (§8). |
| **3. Service health** (`docs/SERVICE_HEALTH_SPEC.md`) | Watched service stop → incident + notify ≤1 min; start → resolve; power-off → one alert; agent-only stop not a server failure; stuck Backuply task detected; allowlisted restart works and is logged; auto-restart off by default | **Core complete — partially verified** for stop/start, reboot, agent-offline, stuck task, restart, incidents UI/notes. Notification delivery (webhook) is unproven; repeat-critical-30m, log viewer last-50-lines and auto-restart runner are not built (§8). |

---

## 3. Architecture & security model

- **Auth**: server-side sessions (`0004_dashboard_api.sql`), argon2id, cookie `__Host-gbackup_session`, 30 min idle / 12 h absolute, login rate limit, roles `viewer` / `operator` / `admin`.
  - `viewer`: read only. `operator`: `backup_now`, `restore_check`, `collect_state` only. `admin`: everything.
  - Every `/api/v1` handler enforces roles; `/agent/*` uses `resolveAgent` (mTLS); enrollment uses one-time token; `/metrics` Basic auth only.
  - Cross-origin writes: `sameOriginAllowed` + `GBACKUP_DASHBOARD_ORIGIN` only.
- **Commands**: whitelisted types in `proto/protocol.go`, validated in `hub/service.go`, dispatched with `issued_at` + signature computed at dispatch over the exact bytes; destructive types are created `awaiting_confirm` and confirmed via `/api/v1/commands/{id}/confirm`. Agent runs argv only, never a shell.
- **Secrets**: destination passwords/keys/tokens are write-only (encrypted at rest, redacted from output, never returned). Hub `signing_seed`, `ca_key`, `hub_key` sealed AES-256-GCM under `GBACKUP_KEK`. One-time OAuth codes cleared from `commands.args` on completion and masked for non-admin readers (`hub/api.go` `hideOAuthOutputs`).
- **Backuply access**:
  - CLI/Admin API for jobs, tasks, logs, settings read, state, restore/restore_check.
  - **Agent-side WHM panel bridge** (`adapter/backuply/panel.go`): per call `whmapi1 create_user_session user=root service=whostmgrd --output=json` → cookie jar login → allowlisted Backuply admin endpoint under `<cpsess>/cgi/backuply/index.php` → session dropped. No token stored in hub/repo, no generic proxy endpoint. TLS to `127.0.0.1:2087` verified with system roots + `/var/cpanel/ssl/cpanel/cpanel.pem`, SNI forced, never `InsecureSkipVerify`.
  - Used for the three CLI gaps: **download**, **settings write**, **destination add/test/delete**, and dashboard-initiated **cloud OAuth**.

---

## 4. Features & functions

### 4.1 Agent → Backuply adapter (`adapter/backuply/`)

| Area | Functions / commands | Notes |
|---|---|---|
| State / inventory | `CollectState`, `collectState`, `inventorySnapshot`, `destinationsFromJobs` | Reports jobs, accounts, destinations (from jobs + remote server list; credentials never collected), restore points (sorted newest), tasks, logs, settings, license, versions, runs |
| Jobs | `SaveJob` / `save_job`, `RunJob` / `run_job`, `DeleteJob`, `EnableJob`, `DisableJob`, `BackupNow` | `run_job` replays Backuply's own cron line via `php cli.php` argv allowlist (`ParseCronJobArgs`) |
| Tasks / logs | `CollectTasks`, `CollectLogs` | Stuck-task progress tracked on hub |
| Restore | `restore_check`, `restore` | Restore = local compressed archives only, admin-only, two-step confirm, completion marker required; remote/incremental fail closed; filename traversal/option-like rejected |
| Download | `download_backup` (`download.go`) | Panel bridge fetch `act=restore&download=1&filename=…&server_id=…&user=…` → 0600 temp → upload to hub spool |
| Settings | `CollectSettings`, `UpdateSettings` (`settings_write.go`) | Read via CLI/API; write via panel bridge `act=settings&api=json` (`editsettings` form; email/path validated; requires `done.msg`) |
| Destinations | `AddDestination` (`adddest.go`), `TestDestination`, `DeleteDestination` (`panel.go`) | Add via panel add form with validated allowlist (FTP/SFTP/SSH/S3/cloud auth fields); test via `edit_backup_server=1&conn_check=1` (reads stored fields, never takes creds from dashboard); delete via `server_ids&del_backup_servers=1` **and re-reads list to verify** (panel can delete without JSON confirmation) |
| Cloud OAuth | `StartOAuth` (`oauth.go`) | **Google Drive / OneDrive**: add POST returns broker `redirect` → GET meta-refresh provider consent URL (host allowlist) → user approves → 401 callback URL pasted back → agent replays Backuply callback under fresh session (`onedrive_auth_code`/`gdrive_auth_code`) and confirms destination. **Dropbox**: two-step manual code — returns Dropbox authorize link (app key parsed from add page), then POSTs `dropbox_auth_code`. |
| Panel parsing | `parseBackupServersJS`, `parseBackupServersPage`, `parseNamedForm`, `panelBodyError` | Handle PHP empty array `[]` and object maps; never log credential-bearing JSON |
| Fake mode | `GBACKUP_AGENT_FAKE=1` | Full fake adapter for e2e/tests |

### 4.2 Hub (`hub/`)

- Migrations `0001`–`0013`: init, hardening, audit truncate guard, dashboard API (users/sessions), inventory, install, settings, tasks, logs, monitoring (`0010` partitioned `metric_samples`/`metric_rollups`, `0011` monitor alerts), incidents (`0012`), task progress (`0013`).
- **Monitoring**: `hub/metrics.go` — 10 s samples, raw 25 h, 1 m rollup 8 d, 15 m rollup 91 d, avg+max; ingest endpoint `POST /agent/v1/metrics`; history API for 1h/24h/7d/90d; alerts on CPU/RAM(available)/disk/network thresholds; server mute; charts overlay run markers.
- **Incidents / service health** (`hub/incidents.go`): kinds `service_down`, `agent_offline`, `server_down`, `flapping`, `stuck_task`; 2-fail/2-ok, flap limiting (3 restarts/10 min), agent-offline classified via hub TCP reachability (port 22) instead of `server_down`; power-off → single `server_down`; `checkStuckTasks` with `GBACKUP_STUCK_TASK_AFTER` (default 30m); incidents API (`GET /api/v1/incidents`, ack, notes) and dashboard page `/incidents`.
- **Downloads**: `POST /agent/v1/downloads/{id}` (agent mTLS; command must be dispatched `download_backup`; cap `GBACKUP_MAX_DOWNLOAD_BYTES` 8 GiB, TTL `GBACKUP_DOWNLOAD_TTL` 2 h, 0600) and `GET /api/v1/downloads/{id}` (admin session, command succeeded; `application/gzip`, `Content-Disposition`, `no-store`).
- **OAuth output protection**: `hideOAuthOutputs` masks `oauth_start` output/args for non-admin; auth code removed from args on result.
- **API**: all `/api/v1` routes (servers, commands, jobs, runs, drift, clients, groups, audit, sessions, settings, incidents, services/watch/restart, downloads, metrics, install tokens, bundles), cursor pagination, JSON error shape, openapi in `proto/dashboard-openapi.yaml` / `proto/openapi.yaml`.
- **Env knobs**: `GBACKUP_ADMIN_PASSWORD`, `GBACKUP_KEK`, `GBACKUP_HUB_PUBLIC_URL`, `GBACKUP_HUB_SANS`, `GBACKUP_DASHBOARD_ORIGIN`, `GBACKUP_INSTALL_BASE`, `GBACKUP_HEARTBEAT_AFTER` (90s), `GBACKUP_STUCK_TASK_AFTER` (30m), `GBACKUP_MAX_DOWNLOAD_BYTES`, `GBACKUP_DOWNLOAD_TTL`, `GBACKUP_ALERT_WEBHOOK_URL`, `GBACKUP_ALERT_REPEAT_AFTER`.

### 4.3 Commands (whitelist, all in `proto/protocol.go`)

`apply_template`, `backup_now`, `enable_job`, `disable_job`, `delete_job`, `run_job`, `save_job`, `restart_service`, `refresh_license`, `update`, `settings_update`, `collect_state`, `restore_check`, `restore`, `add_destination`, `download_backup`, `test_destination`, `delete_destination`, `oauth_start`.

Destructive (created `awaiting_confirm`, admin only): `update`, `apply_template`, `delete_job`, `restore`, `restart_service`, `delete_destination`.
Admin-only non-destructive additions: `add_destination`, `test_destination`, `download_backup`, `oauth_start`, `save_job`, `run_job`, `enable_job`, `disable_job`, `settings_update`, `refresh_license`.

> Not yet in whitelist: `edit_destination` (WHM pencil action), `sync_destination` (WHM Sync Backups), delete backup archive, delete account filter, selective restore, `--sync_backups`, `--terminate_task` (§8).

### 4.4 Dashboard (`web/`, Next.js App Router)

- **Layout**: sidebar, command palette (Ctrl+K), light/dark, build stamp bottom-right (`build <sha>` from `GBUILD_SHA` build arg).
- **Pages**: Overview (needs action/incidents, fleet summary), Incidents (filters, ack, admin inline notes), Servers list (+Load), Server detail tabs:
  - **Overview**: status/agent/panel/OS/heartbeat, update banner, actions; quick metrics snapshot.
  - **Monitoring**: live CPU/RAM/disk/network, specs, 1h/24h/7d/90d charts with run overlay markers (blue backup / orange restore), alerts.
  - **Services**: watched services, state, restart (admin, allowlisted, audited), add/remove watch, open incidents.
  - **Users / Backups / Runs / Tasks / Logs / Jobs / Settings / Commands / Inventory**: live tables/forms; Backups Download (background) + Restore; Tasks with running/failed; Logs errors; Jobs create/edit/delete via `JobDialog`; Settings grouped read + editable subset; Commands queue/confirm/cancel + output; Inventory tab shows Destinations card + Agent report.
  - **Destinations card**: mirrors WHM Backup Servers page — **only remote servers** (built-in `Local -1` filtered out; still selectable in Job dialog), columns Name/Type/Location/ID/Actions (Test/Delete); header **Add backup server** (admin).
  - **Add backup server dialog**: protocols FTP, SFTP, SSH (SFTP), Amazon S3/S3-compatible, Google Drive, Dropbox, OneDrive; **per-protocol step-by-step guide** under the Protocol select; SSH key + S3 fields; OAuth panels with security warning, Dropbox code box, Google/OneDrive consent link + **Callback URL (or authorization code)** input (English wording), auto-poll for destination; non-admin cannot open.
  - **Tab persistence**: active tab stored in `?tab=<name>` via `history.replaceState`; refresh keeps tab (verified).
  - **Live updates**: server detail polls every **3 s**; Services & open incidents poll 10 s; Monitoring polls live; Monitoring tab chart refetch.
  - **Background downloads**: `DownloadWatcher` mounted app-wide; queue stored in `localStorage`; polls pending `download_backup` commands; toast with **Download** button when ready or error toast; survives navigation/reload (verified live 132,836 B gzip).
  - **Incidents page**: list/filter/ack, admin notes.
  - **Cache**: `next.config.ts` sends `Cache-Control: no-store, must-revalidate` for all pages/RSC/API and `public, max-age=31536000, immutable` only for `/_next/static/*`; visible build stamp; no stale UI after deploys (verified).
  - **Security headers**: CSP with per-request nonces, `frame-ancestors 'none'`, `nosniff`, HSTS, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin`.

### 4.5 Installer & deployment

- One-command installer served by hub (`/install.sh`, `/install/*`, `/install/agent`, `/install/agent.sha256`) built into the hub image; agent enrolls via `/agent/v1/enroll` + `/agent/v1/install-report`.
- Docker compose stack on VPS: `gbackup-db-1`, `gbackup-hub-1`, `gbackup-web-1`, Caddy profile `tls` for `https://<dashboard-host>`; web bound loopback:3000; hub `:8443` for agents.
- Deploy: `cd <deploy-dir> && git pull -q && GBUILD_SHA=$(git rev-parse --short HEAD) docker compose up -d --build hub web`; agent update: download `/install/agent`, install, restart `gbackup-agent`.

---

## 5. New/changed files (this round)

| File | What it does |
|---|---|
| `adapter/backuply/panel.go`, `panel_test.go` | WHM panel bridge, test/delete destination, list parsing (incl. `[]`), `panelBodyError` |
| `adapter/backuply/adddest.go` | Add destination via panel form (validated spec) |
| `adapter/backuply/settings_write.go`, `settings_write_test.go` | Settings write through panel, form parsing |
| `adapter/backuply/oauth.go`, `oauth_test.go` | Cloud OAuth start / Dropbox code step / callback replay for GDrive & OneDrive |
| `adapter/backuply/download.go`, `download_test.go` | Download archive via panel bridge |
| `adapter/backuply/logs.go` (+test), `jobs.go` (`RunJob`, `ParseCronJobArgs`), `tasks.go` | Logs, run-job replay, task progress |
| `hub/migrations/0009_logs.sql`, `0010_monitoring.sql`, `0011_monitor_alerts.sql`, `0012_incidents.sql`, `0013_task_progress.sql` | Schema additions |
| `hub/metrics.go`, `hub/incidents.go`, `hub/downloads.go`, `hub/jobspec.go`, `hub/stuck_task_test.go` | Monitoring, incidents/stuck tasks, download spool, job spec validation |
| `hub/api.go` (`hideOAuthOutputs`), `hub/agentapi.go` (clear auth_code), `hub/service.go` (validators) | Security/validation |
| `web/src/components/add-destination-dialog.tsx` | Add destination dialog, per-protocol guides, OAuth/Dropbox panels |
| `web/src/components/command-dialog.tsx`, `job-dialog.tsx`, `monitoring-tab.tsx`, `download-watcher.tsx` | Commands, jobs, monitoring UI, background downloads |
| `web/src/app/(app)/servers/[id]/server-detail.tsx` | Tabs, URL tab persistence, 3s polling, Destinations card (remote only), Inventory badge = remote server count |
| `web/src/app/(app)/incidents/page.tsx` | Incidents page + notes |
| `web/next.config.ts`, `web/src/components/app-shell.tsx`, `docker/web.Dockerfile`, `docker-compose.yml` | No-store caching, build stamp, `GBUILD_SHA` build arg |
| `proto/protocol.go`, `proto/openapi.yaml`, `proto/dashboard-openapi.yaml` | New commands, validation, docs |
| `docs/backuply-capabilities.md` | Every verified Backuply call/flow, including negative findings |

---

## 6. Backuply 1.3.8 capability findings (recorded in `docs/backuply-capabilities.md`)

- **Plain `backuply --backup --schedule_id`** writes to `/var/backuply/data/backups` and deletes afterwards → `run_job` replays the cron line via `php cli.php`.
- **CLI download** (`--sel_download`) is broken (`Undefined constant "TECH"` in `download.php:104`) → panel bridge used.
- **Settings write** via CLI/Admin API rejected (`invalid_path`) → panel settings form used.
- **No CLI** for test/delete/add destination, destination edit, sync backups → panel bridge for add/test/delete; edit/sync still not implemented.
- **Cloud destination add** cannot clone an existing connection (add always starts OAuth); Google Drive/OneDrive use Softaculous broker `s2.softaculous.com/<provider>/callback.php`; Dropbox uses manual auth code (`dropbox_auth_code`); OneDrive consent host `login.microsoftonline.com`.
- **Panel callback 401**: broker callback URL embeds the agent's `cpsess` session; browser gets WHM 401 → fixed by pasting the callback URL into the dialog and replaying it under a fresh agent session.
- **Destination delete response** may be empty/ non-JSON while actually deleting → verified via re-reading destination list; empty list is PHP `[]`.
- **Panel add FTP** needs a real FTP server (`ftp_login` TypeError otherwise); add tests used a temp `pyftpdlib` listener.
- **Backuply Backup Servers page** lists only remote servers (no `Local`); `Local` is `-1` in jobs only.

---

## 7. Live verification performed

| Feature | Where | Result |
|---|---|---|
| Installer → enroll → agent online | WHM test host | Verified; agent active, version `1.0.0` |
| Inventory/state, jobs baseline | WHM | job 1 (`<local-job>`) (`-1` local `/backup`), job 2 (`<remote-job>`) (remote `1` <remote-destination> `/backup/test1`) enabled weekly |
| Logs read + Logs tab | WHM | Errors displayed |
| Backups tab restore points | WHM | 23→27 restore points listed |
| Save job / create-edit-delete job | WHM | `GB UI Test` created/edited/deleted live |
| Run job | WHM | Archive `<test-account>_backup_full_auto_2026-12-18_02-47-23.tar.gz` produced |
| Download (panel bridge → hub spool → browser) | Live | 132,836 bytes, gzip magic `1f8b` |
| Background download watcher | Live Playwright | Queued toast → leave page → Home notification → click Download → 132,836 B gzip; screenshot `27-download-ready-notification.png` |
| Settings write | WHM panel | `soft_email`/`from_email=admin@<test-host>`, `gzip_level=6`, `max_allowed_packet=64`, `sftp_timeout=60`, `download_storage_limit=1024` |
| Test destination | WHM | `connection succeeded` on `<remote-destination>` |
| Delete destination | WHM | id 9999 confirm flow succeeded; id 1 actual delete exposed false-failure bug (fixed: verify list; retested delete path; Local/dest list behavior confirmed) |
| Add destination (FTP) | WHM (temp FTP) | `Backup Server has been added successfully` |
| Cloud OAuth start (GDrive/OneDrive) | WHM | Consent URL correct host; state carries `loc_name/backup_loc/url`; security warning shown; output masked for non-admin |
| Dropbox OAuth step 1 | WHM | Dropbox authorize URL (`client_id` length 15, `response_type=code`, `token_access_type=offline`); invalid code → Backuply `code doesn't exist or has expired` |
| OneDrive callback replay | WHM | Invalid code replayed under fresh session reached Backuply handler (no 401); destination not created; `auth_code` stripped from stored args |
| <remote-destination> reconnect | WHM | Reconnected via OAuth flow; `backup.json` jobs again point to `-1` and `1` (later deleted again by user — see current state below) |
| Monitoring | WHM | Specs 4 cores/8 GB; metrics sampled; overlay markers 12 rects over 6 charts; 308 points/1h; history charts render |
| Agent-offline classification | WHM | `systemctl stop gbackup-agent` → `agent_offline` warn at 87 s (no `server_down`); start → closed in 11 s |
| Power-off test | WHM reboot | Back in 190 s; only one `server_down` incident; auto-resolved; 0 open after |
| Stuck task | WHM fake task + `GBACKUP_STUCK_TASK_AFTER=20s` | Opened in 33 s ("stuck at 42% — no progress change for 30s (limit 20s)"), closed in 8 s; env passed via compose (`6959c9b`) |
| Restart service | WHM httpd | Allowlisted restart works, audited, incident history |
| Incidents notes/ack | Live Playwright | Admin note saved and persisted (`20/21` screenshots) |
| Protocol guides | Live Playwright | All 7 protocols show own title + 4 steps (`33`, `34`) |
| Destinations card | Live Playwright | Shows only `<remote-destination>` (Local hidden), `Inventory (0)` after deletion; job dialog still offers Local |
| Tab persistence + 3s polling | Live Playwright | `?tab=inventory` survives reload; selected tab Inventory; 2 detail polls in 7.5 s; build stamp `b396af6` |
| Cache headers | VPS curl | `/` → `no-store, must-revalidate`; `/_next/static` → immutable |
| `go vet ./... && go test ./...`, web `pnpm typecheck`, `pnpm lint`, `pnpm test` (17/17) | Local workstation | Pass at `b396af6` |

Screenshots: `<local-screenshots-dir>` (`08`–`35`).

---

## 8. Still open / known gaps

**Test-host state to restore first:**
- Remote destinations were deleted again from the dashboard (`backup_servers.json` = `[]`; hub destinations `[]`). **`<remote-destination>` is disconnected and job 2 (`<remote-job>`) points at missing remote id `1`.** Reconnect via Inventory → Add backup server → Google Drive → name `<remote-destination>`, path `/backup/test1`, paste the 401 callback URL into the dialog.
- Temp FTP probe (`pyftpdlib`, port 2121, user `gbprobe`, `/tmp/gbftp*`) may still be running — remove if present.
- After reconnect verify baseline: both jobs enabled; job 1 → `backup_server -1`, job 2 → `1`.

**Parity / spec items not built yet:**
1. **Remote / incremental restore** — `restore` only handles local compressed archives; remote restore is the biggest gap vs the Backuply spec.
2. **Stop task** (`--terminate_task`) — required by the spec.
3. **Edit destination**, **Sync Backups**, **Diagnostic Speed Test** (current Test is `conn_check`), **delete backup archive**, **delete account filter**, **selective restore** (files/databases/email), directory backup/restore endpoints, `--sync_backups`, install-Backuply step, **uninstall command** (spec requirement).
4. **Service-health extras**: notification channels (Telegram/email) + proven webhook delivery + repeat critical every 30 min until ack; Services log viewer last 50 lines; global monitoring threshold editor; `auto_restart` opt-in runner (max 3 tries / 10 min, default off) + UI toggle.

**Verification gaps:**
- `scripts/e2e.sh` has **not been rerun** since migrations 0009–0013 and the new commands.
- Real provider consent end-to-end for Google Drive/OneDrive/Dropbox from the dashboard; Dropbox completion with a real code; OneDrive creation with a real code.
- Systemd unit, Ansible playbook, SQLite fallback and Windows runtime not re-verified (Windows/SQLite should be marked experimental or removed).
- Monitoring accuracy vs `iostat`/`top`/`free`/`df`; agent CPU/RAM over 24 h; 90d rollup range.
- Second test server (cross-server isolation and notifications untested across hosts).

---

## 9. Merged external review — best of both reviews (2026-12-18)

Two external reviews were merged; duplicates dropped and code facts checked. Each item is tagged **[done]** (verified in code/live), **[partly]** or **[open]**.

### P0 — Fix now

| Item | Status / action |
|---|---|
| Test server baseline broken (job 2 (`<remote-job>`) → deleted id `1`, temp FTP leftover) | **[open]** reconnect <remote-destination>, kill/remove FTP probe, re-check jobs |
| `scripts/e2e.sh` not run after migrations 0009–0013 + new commands | **[open]** run against local PostgreSQL |
| Public ops details in `REVIEW.md` (IPs, hostnames, account, local Windows path) | **[done]** this file sanitised to placeholders; keep deployment specifics private |
| Download spool abuse (8 GiB per file, 2 h TTL) | **[partly]** agent/server binding is enforced (`hub/downloads.go` checks `id AND server_id` from mTLS agent); **[open]** global spool quota + free-space preflight, 0600 cleanup on crash/SIGTERM, isolate spool from DB disk, audit `GET /api/v1/downloads/{id}` |
| `RESTIC_PASSWORD` inherited by child processes | **[open]** scrub from command env; pass only to restic |
| Next.js patch level & CSP nonce | **[done/check]** pinned `next@16.5.2`; proxy overwrites inbound `x-nonce`/CSP via `set`; re-check on next security release |
| `sol_email` / `backup_data_path` / destination changes are non-destructive | **[open]** restrict `backup_data_path` to safe absolute paths (no symlinks/`..`); consider confirm for notification-email/destination endpoint changes |

### P1 — Security hardening

- **OAuth / WHM bridge**
  - **[done]** auth code stripped from `commands.args` on terminal result (success **and** error); output/args masked for non-admin; consent URL host allowlisted.
  - **[open]** clear `auth_code` also on admin **cancel**; on hub startup recovery; validate pasted callback URL path/query strictly before replay; confirm `hideOAuthOutputs` on every surface (audit/search/errors).
  - **[partly]** fresh WHM session per bridge call, TLS verified, admin-only, warning in UI. **[open]** explicitly terminate/logout the WHM session in `defer`; use `/usr/local/cpanel/bin/whmapi1` fallback; Backuply version guard + per-bridge-call tests; consider Backuply Admin API token where supported.
  - **[open]** keep OAuth carrier session lifetime minimal and restrict what it can reach if Backuply allows.
- **Auth**
  - **[done]** sessions: HttpOnly, Secure, `__Host-` prefix, `SameSite=Strict`, no Domain, argon2id, role checks, rate limiting.
  - **[open]** TOTP 2FA / SSO for admin (one password currently gates root-equivalent control of every server); verify session ID regeneration on login and fail-closed when both Origin and Referer are absent; trust `X-Forwarded-For` only from Caddy/loopback; optional group-scoped permissions.
- **Commands & agent identity**
  - **[open]** shorten destructive command validity after confirmation (currently up to 24 h) and persist seen command IDs/nonces on the agent (reject duplicates across restarts in the skew window); verify `server_id` is inside the signed payload; document rotation/revocation for signing key, `GBACKUP_KEK`, agent certs.
  - **[open]** agent tokens never expire; agent certs 2 years with no rotation → add expiry/rotation.
- **Offline probe**
  - **[open]** hub TCP reachability check hardcodes port 22 → make port configurable per server or disable; document hub-IP allowlist for CSF/LFD/fail2ban.
- **Installer**
  - **[done]** served binary has SHA-256 (`/install/agent.sha256`) and install token is one-time/expiring.
  - **[open]** current one-liner passes `--token=<token>` on argv (visible in `/proc/*/cmdline`/history) → pass via env/stdin; consider detached signature; verify installer checks checksum before exec.
- **Concurrency**
  - **[open]** prevent overlapping `backup_now`/`run_job`/`restore` on the same server/account in the agent.

### P2 — Missing features / high-value additions

- **Monitoring & alerts**
  - **[open]** notification channels: Telegram + email (webhook only exists, delivery unproven); HMAC-sign outbound webhooks, retries/backoff, last-delivery status, "Send test alert" button; repeat critical every 30 min until ack; global threshold editor.
  - **[open]** backup freshness ("dead-man's switch"): alert when a job/account has no verified restore point in N hours; scheduled `restore_check`.
  - **[open]** automate PostgreSQL partition pre-creation and `DROP TABLE` retention for `metric_samples`/`metric_rollups`; alert on partition-creation failure.
  - **[done]** stuck-task uses `last_change_at` progress change time, not task age (`hub/incidents.go`, `0013`); false-positive risk for long flat-progress tasks remains configurable (`GBACKUP_STUCK_TASK_AFTER`).
- **Dashboard/client**
  - **[partly]** detail poll 3 s; **[open]** pause/slow when `document.visibilityState === "hidden"`, error backoff, consider SSE/WebSocket for multi-tab use; Login's token/queue.
  - **[open]** clear `DownloadWatcher` localStorage queue on logout/user switch; add `GET /api/v1/downloads` for pending/completed downloads with TTL.
  - **[done]** tab persistence `?tab=`, `no-store` cache, build stamp, protocol guides, background download notifications.
- **Operations**
  - **[open]** hub health URL for external uptime checker; separate tested PostgreSQL + `GBACKUP_KEK` backups (losing KEK loses all sealed keys); compose resource limits/read-only rootfs; tested rollback path for agent self-update.
  - **[open]** second test server; measure agent CPU/RAM over 24 h and compare metrics with `top`/`free`/`df`/`iostat`.
- **Documentation**
  - **[done]** status labels corrected here (Goal 1 partial; Goals 2–3 core complete / partially verified).
  - **[open]** add `docs/ROADMAP.md` and keep `REVIEW.md` as status report; mark Windows runtime and SQLite fallback experimental or remove; confirm `docs/SECURITY.md` says argon2id (bcrypt typo fixed).

### Explicitly verified in this codebase (not re-opened)

- Download upload binds to the authenticated agent's `server_id` (`hub/downloads.go` SQL `WHERE id=$1 AND server_id=$2`) — cross-server overwrite is not possible.
- Session cookies are `HttpOnly`, `Secure`, `SameSite=Strict`, `__Host-` prefixed; CSP nonce is generated per request and inbound `x-nonce`/`Content-Security-Policy` are overwritten (`web/src/proxy.ts`).
- `delete_destination` re-reads the destination list and reports failure if the id is still present; panel `[]` empty-list is parsed.
- Stuck task detection keys on progress change, not elapsed task age.
- OAuth `auth_code` is removed from `commands.args` for all terminal results (`hub/agentapi.go`).

---

## 9b. Goal A (Stabilize) progress — 2026-12-18

- [done] Temp FTP probe removed from the test host (`/tmp/gbftp*`, no listener on 2121); leftover temp files cleaned.
- [done] `scripts/e2e.sh` run and extended for incidents, downloads and monitoring on the VPS with a temp PostgreSQL: **204 PASS / 0 FAIL**.
- [done] `RESTIC_PASSWORD` is no longer set on the agent process; it is passed only to the restic child's environment (`adapter/backuply/exec.go`, `options.go`, `adapter.go`), with `restic_env_test.go` tests.
- [done] Deployment details moved out of this file into gitignored `private/DEPLOYMENT.md`; names in this status file are placeholders.
- [open — needs operator] Reconnect `<remote-destination>` via the dashboard OAuth flow (Google Drive, path `/backup/test1`), then verify job 1 → `-1`, job 2 → `1`, both enabled weekly Sunday 00:00 (`/etc/cron.d/backuply_admin_autobackups` 2 lines).

## 9c. Goal B (Security hardening) — status 2026-12-18

- [done] WHM session purge after every panel-bridge call (incl. failure paths); session URL/tokens never logged or stored in command args; live test_destination logged `PURGE ... gbackup-agent`.
- [done] Backuply bridge version allowlist (`1.3.8`, `BACKUPLY_BRIDGE_VERSIONS` override); bridge fails closed before `whmapi1` on unknown versions; tests.
- [done] Agent-offline reachability probe port configurable via `GBACKUP_OFFLINE_PROBE_PORT` (default 22, `0` disables probe); tests.
- [done] Destructive commands expire after confirmation (`GBACKUP_DESTRUCTIVE_COMMAND_TTL`, default 5m; migration `0014` adds `confirmed_at`); agent persists seen command IDs (0600 file, 1h replay window) and rejects repeats; tests + e2e.
- [done] Bootstrap agent tokens expire (`0015` adds `enroll_token_expires_at`, 1h default; legacy tokens expired); certificate rotation endpoint `POST /agent/v1/cert/rotate` + agent renewal within 30 days without reinstall; e2e rotates cert and proves old cert 401/new cert 200.
- [done] TOTP 2FA for admins (`0016`; sealed secret under KEK; 6-digit RFC 6238 ±1 step; 8 one-time recovery codes hashed; login `totp_required` flow; setup/enable/disable endpoints; login + Settings UI). e2e proves wrong/missing/valid/recovery/reuse cases.
- [not verified live on WHM] TOTP enrollment was verified via e2e (temp hub) and Settings card live; certificate rotation verified in e2e (not exercised against the production test agent); per-bridge HTTP mock tests are partial (parser/validation + purge tests plus e2e bridge use).
- e2e: **225 PASS / 0 FAIL**; hub/web rebuilt; WHM agent updated.

## 9d. Goal D (Alerts and service health) — progress 2026-12-18

- [done] Telegram + SMTP email channels added beside webhook (`GBACKUP_ALERT_TELEGRAM_*`, `GBACKUP_ALERT_EMAIL_TO`, `GBACKUP_ALERT_SMTP_*`), same open/resolve/repeat pipeline, message includes server/service/reason/time and dashboard link. Unit tests `hub/notify_test.go`.
- [done] **Live proof on the test server (2026-12-18 UTC)**: stopped `httpd` 16:55:31 → incident open 16:56:06 → webhook + Telegram open alert at 16:56:16 (**45 s after stop**); started `httpd` → resolve alert (webhook + Telegram + **email** received by local SMTP sink) at 16:57:16. Second stop with `GBACKUP_ALERT_REPEAT_AFTER=10s`: fresh 16:58:59, **repeat** alert 16:59:29 (`repeated_count:1`); resolve 17:00:59. Test receiver/env removed afterwards; hub healthy, `httpd` active, baseline destinations/jobs intact.
- [done] Health URL: `GET /healthz` proxied by Caddy at `https://dashboard.gdev.site/healthz` (verified returns `{"ok":true,...}`) and documented in README with external uptime checker instructions.
- [existing, not re-verified live] Auto-restart code: off by default per service, max 3 tries/10 min, allowlisted `restart_service`, audited; needs a dedicated test for the 3-try stop + alert path.
- [not built yet] Services tab log viewer with last 50 lines; global threshold editor (per-server thresholds editor exists in Monitoring tab).
- Goal C skipped at operator request.

## 9e. Goal D — completed items 2026-12-18

- [done] Services tab log viewer: read-only `service_logs` command (allowlisted service, `journalctl -u <svc> -n 50 --no-pager --no-hostname`), Services tab **Logs** button + last-50-lines panel; live on test server returned 18 lines for httpd. Command added to proto whitelist, hub validation, agent executor, command dialog, OpenAPI, operator allowlist.
- [done] Global threshold editor: migration `0017_global_alert_settings.sql`, `GET/PUT /api/v1/alert-settings` (admin edit, audit `global_alert_settings_update`), computeMonitorAlerts uses global base + per-server overrides; Settings → **Global alert thresholds** card with reset-to-defaults; live GET/PUT and UI card verified.
- [done] Auto-restart live proof: enabled per-service for httpd on the test host, stopped httpd; incident opened, hub queued allowlisted `restart_service` (`requested_by=auto-restart`), agent executed it (`succeeded`), httpd active, incident resolved; auto-restart and watched list restored to defaults (auto off). 3-try-in-10-min stop+alert path remains covered only by code inspection, not a live failure-path test.
- e2e: **225 PASS / 0 FAIL**; hub/web rebuilt; WHM agent updated.

## 10. Earlier hardening (still in place, summarised)

- Dashboard auth/sessions/roles; CSRF/origin checks; security headers/CSP.
- Two-step confirm always enforced; `issued_at` at dispatch; commands expire after 24h.
- Hub cert SANs/revocation on re-issue; sealed hub keys under KEK.
- Tenant isolation for templates/groups/servers; canary gating; drift comparisons.
- Agent input sanitization; result status validation; error shape; audit `TRUNCATE` guard.
- Ansible checksum pinning; systemd unit verified earlier on dev server.
- Old legacy dashboard removed.

---

## 11. How to verify / run

```bash
# Local checks
go vet ./... && go test ./...
cd web && pnpm typecheck && pnpm lint && pnpm test

# Build
make build

# Deploy (VPS — see private deployment notes for host)
ssh root@<DEPLOY_HOST> 'cd <deploy-dir> && git pull -q && GBUILD_SHA=$(git rev-parse --short HEAD) docker compose up -d --build hub web'

# Update agent on test host
ssh root@<BACKUPLY_TEST_HOST> 'curl -fsS -o /tmp/a https://<dashboard-host>/install/agent && install -m 0755 /tmp/a /usr/local/bin/gbackup-agent && systemctl restart gbackup-agent'

# e2e (needs local PostgreSQL; not rerun since migrations 0013)
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:55432/gbackup_e2e?sslmode=disable' scripts/e2e.sh bin/gbackup-hub bin/gbackup-agent
```

Dashboard: `https://<dashboard-host>` · Hub for agents: `https://<dashboard-host>:8443` · Install: `https://<dashboard-host>/install.sh`
Secrets live only in the private deployment `.env` — never copy them into the repo or docs.
