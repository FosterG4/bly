# GBackup — Dashboard & Tool Function Reference

This document explains what every screen, button, command and background function in GBackup does.
For install/deploy instructions see [README.md](README.md); for the live test-server notes see [AGENTS.md](AGENTS.md).

## 1. What GBackup is

GBackup is a hub-and-agent system that **manages and monitors Backuply Server** on many WHM/cPanel hosts.

| Component | Runs where | Job |
|---|---|---|
| **Dashboard** (`web/`) | Docker (`web`, Next.js) | Browser UI. Proxies `/api/v1/*` to the hub. Never talks to clients. |
| **Hub** (`hub/`) | Docker (`hub`, Go) | HTTPS JSON API on `:8443` (mTLS for agents), sessions/roles, PostgreSQL store, drift engine, alerts, scheduler. Never connects to clients. |
| **Database** | Docker (`db`, PostgreSQL 16) | Clients, groups, servers, templates, assignments, commands, runs, audit log, users, sessions, encrypted hub keys. |
| **Caddy** (optional) | Docker (`caddy`, profile `tls`) | Terminates Let's Encrypt HTTPS for the dashboard domain and proxies to `web:3000`. |
| **Agent** (`agent/`, Go, root) | Each Backuply client | Polls the hub outbound over HTTPS, verifies signed commands, executes them via the Backuply adapter, reports state and results. |

Flow: dashboard → hub API → `commands` table → agent polls `/agent/v1/sync` → agent executes with the Backuply CLI
(`/usr/bin/backuply`) → posts the result and a fresh state report → hub updates `servers`, `runs`, `commands`,
drift and alerts.

## 2. Sign in and roles

**Login page (`/login`)** — username + password form. Passwords are hashed (bcrypt) and must be at least 12 characters.
Successful login sets an HttpOnly `__Host-` session cookie (Secure; requires `https://` or `localhost`). Failed attempts
are rate-limited per IP (`GBACKUP_TRUSTED_PROXIES` controls proxy header trust). All `/api/v1/*` routes except login
require a session (`401` without one); cross-origin POST/PATCH/DELETE requests are refused (`403`) unless the Origin is
listed in `GBACKUP_DASHBOARD_ORIGIN` or same-origin.

| Role | Can do |
|---|---|
| **viewer** | Read-only: see every page and API GET. No writes, no queued commands. |
| **operator** | Everything a viewer can, plus queue non-destructive commands `backup_now`, `restore_check`, `collect_state` and refresh drift. |
| **admin** | Everything: manage clients/groups/servers/templates/assignments/users, issue agent bundles, queue **all** command types, confirm or cancel `awaiting_confirm` commands, delete things. |

## 3. Sidebar navigation

The sidebar is grouped into **FLEET**, **CONTROL** and **ACCESS**, with **Settings** in the footer. Badges show counts
(e.g. the amber number on **Drift** = number of drifted desired jobs).

### FLEET

#### Overview (`/`)
Fleet health dashboard.
- **Stat cards:** Servers healthy, Failed runs (24h), Drift, Disk low (under 10 % free).
- **Backup results, 14 days** chart — completed vs failed backup runs per day.
- **Needs action** — the live alert list (`GET /api/v1/alerts`): `heartbeat` (agent offline), `never_seen`,
  `failed_backup`, `missed_schedule`, `freshness`, `drift:*`, `disk`, `log_error`, `restic`. Shows "All clear" when none.
- **Servers** card — per-server status, heartbeat, Backuply version, last backup.
- **Recent runs** — latest backup/restore results.

#### Servers (`/servers`)
The fleet register.
- Search by name/hostname/client; filter by client; register a new server (**admin**): pick client, optional group,
  name and hostname.
- **Server detail page (`/servers/{id}`)** — header shows status pill (healthy / offline / disabled), client/group,
  hostname, last-seen age, and action buttons:
  - **Backup now** (operator) — queues `backup_now` (asks for cPanel user).
  - **Restore check** (operator) — queues `restore_check`: non-destructively verifies the newest (or named) archive for a user.
  - **Collect state** (operator) — queues `collect_state`: forces an immediate full state report.
  - **Restore backup** (admin) — queues `restore` (destructive, requires confirmation).
  - **Issue bundle** (admin) — creates a new agent enrolment bundle (`server_id`, `hub_url`, token, CA cert, client cert/key, hub public key); re-issuing revokes the previous token and certificate serial.
  - **Edit** (admin) — rename / move server.
  - **Disable / Enable** (admin) — stops or resumes agent polling.
  - **Delete** (admin) — removes the server record.
  - **More actions** (admin): **Refresh license**, **Update settings**, **Update Backuply** (destructive).
  - **Tabs:**
    - **Overview** — host/OS/panel/Backuply version, license (type, status, licensed-to, valid-till), UTC offset,
      backup data path, disk usage bars, restic integrity (snapshots, last check, OK/message), desired jobs & drift,
      errors and warnings from Backuply log files.
    - **Jobs** — jobs observed on the client (record key, name, enabled, schedule cron, method, type, retries, excludes, source API/SQLite).
    - **Inventory** — accounts (username, status, backups count), destinations (local path and remote servers with
      id/type/location; credentials never collected) and restore points (filename, type, method, date, size, tech).
      Accounts/restore points refresh at most every 60 s; jobs and runs every poll.
    - **Runs** — backup/restore/backup_now history for this server.
    - **Commands** — queued/executed commands for this server with confirm/cancel and output viewer.

#### Jobs (`/jobs`)
Declarative job management with two tabs.
- **Templates** — reusable desired job definitions: client scope (or global), job name, backup method
  (`compressed`/`incremental`), backup type (`full`/`partial`), destination (`backup_server`: `-1` local or remote id),
  backup path, schedule (hourly / daily / weekly / monthly / custom cron), users or "all", excludes, max retries,
  rotation limit, enabled flag. Create / edit / delete (**admin**).
- **Assignments** — attach a template to a **group** or a single **server**. Group assignments support a
  **canary server** with `rollout_canary`: the rollout stays gated until promoted (`POST /api/v1/assignments/{id}/promote`),
  even if the canary server is deleted. One desired job per name per server; a direct server assignment beats a group assignment.

#### Runs (`/runs`)
All recorded runs across the fleet, newest first: Started, Server, Kind (`backup`, `backup_now`, `restore`,
`restore_check`, `apply_template`, `enable_job`, `disable_job`, `delete_job`), User, Job, Type, Status, Size, Message.
Runs come either from Backuply's own task list (`backuply --backup_status --all --json`, ingested on every agent sync)
or from executed commands. Filter by status/kind and search text.

### CONTROL

#### Commands (`/commands`)
The command queue and history.
- Status tabs: **All, Awaiting confirm, Pending, Dispatched, Succeeded, Failed, Rejected, Cancelled**; text search.
- **Queue command** dialog: pick server and command type; fields depend on the type (user, filename, job name,
  template, soft-email path, backup data path). Destructive commands (`update`, `apply_template`, `delete_job`, `restore`)
  are always created as **awaiting confirm** — creation never accepts a confirmation.
- **Confirm** / **Cancel** buttons on `awaiting_confirm` commands (admin). Confirming sets the signature time
  (`issued_at`) at dispatch; the agent only executes signed, whitelisted commands.
- **Command output** dialog shows exit code, stdout/stderr and error text.
- Unconfirmed or undelivered commands expire after `GBACKUP_COMMAND_TTL` (default 24 h).

#### Drift (`/drift`)
Compares desired jobs (from assigned templates) with jobs actually observed on each server.
- Kinds: **missing** (desired job absent on the client), **disabled** (present but disabled), **spec_mismatch**
  (schedule/type/destination/path differs), **extra** (job exists on the client without a template — informational).
- **Recompute drift** button (`POST /api/v1/drift/refresh`, operator+) — drift is also recomputed after every state ingest,
  apply and job command.
- **Apply template** on a drifted job (admin) — opens the confirmation dialog and queues `apply_template`, which creates
  or updates the Backuply job from the template.

### ACCESS

#### Clients (`/clients`)
Clients and groups. Clients own servers and templates; groups are clients' collections used to target template
assignments. Create/rename/delete clients and groups (**admin**). Templates, groups and servers of one client never mix
with another client's.

#### Audit (`/audit`)
Append-only log of security-relevant actions (latest 200 entries): logins/logouts, user and password changes,
client/group/server/template/assignment edits, bundles issued, commands queued/confirmed/cancelled, etc.
Filter by actor/action/entity and free-text search.

### Footer — Settings (`/settings`)
- **Account** tab — change your own password; choose the UI theme (light/dark/system).
- **Users** tab (admin) — add users (username, role, password ≥ 12 chars), change role, reset password, delete users
  (you cannot delete yourself).

## 4. Command reference

| Command | Destructive (needs confirm) | Args | Who may queue | What the agent does |
|---|---|---|---|---|
| `backup_now` | no | `user` | operator/admin | `backuply --backup --user=U --type=full --admin_backup=1`; skips (fails) if Backuply says the user doesn't exist |
| `restore_check` | no | `user`, optional `filename` | operator/admin | Verifies the newest (or named) archive: exists, not a symlink, non-empty, archive readable, sidecar metadata valid |
| `restore` | **yes** | `user`, optional `filename` | admin | `backuply --restore --user … --type … --backup_server … --local_backup_path …`; requires "Restore process completed" in output |
| `collect_state` | no | — | operator/admin | Forces a full state collection immediately |
| `refresh_license` | no | — | admin | `backuply --refresh-license` |
| `enable_job` / `disable_job` | no | `job_name` | admin | Toggles `schedule_status` of the Backuply job |
| `apply_template` | **yes** | `template_id` | admin | Creates/updates the Backuply job from the template |
| `delete_job` | **yes** | `job_name` | admin | Removes the scheduled Backuply job (`remove_schedule=1 delete_record=…`) |
| `settings_update` | no | `soft_email`, `backup_data_path` | admin | Updates Backuply settings |
| `update` | **yes** | — | admin | Runs the Backuply updater |

Command status lifecycle: `awaiting_confirm → pending → dispatched → succeeded | failed | rejected | cancelled | expired`.

## 5. State the agent collects (every sync)

- **Inventory:** hostname, OS, panel + version, Backuply version, license, backup data path, client UTC offset.
- **Jobs** — from `backuply --api act=backup` (fallback: read-only SQLite job discovery). Schedule cron is normalised
  (UI-created jobs nest it under `weekly_schedule` etc.), `backup_server` labels resolved to ids (`-1` local / N remote).
- **Accounts / destinations / restore points** — `--list_accounts --json`, job list `backup_servers` map (name, type,
  location only), `--list_accounts --user=U --json`.
- **Backup runs** — from `--backup_status --all --json`.
- **Disk usage**, **error log tails** (`error_log.log`, `admin_backup.log`, `admin_enduser_backup.log`),
  **restic integrity** (when a restic repo is configured), **task DB health** (`--check_task_db`).

## 6. Alerts (Overview → Needs action, `GET /api/v1/alerts`)

| Kind | Level | Raised when |
|---|---|---|
| `heartbeat` | error | agent silent longer than `GBACKUP_HEARTBEAT_AFTER` (compose default 90 s) |
| `never_seen` | warn | server registered but agent never synced |
| `failed_backup` | error | newest backup run failed within `GBACKUP_FAILED_ALERT_WINDOW` (default 24 h) and no later success |
| `missed_schedule` | error | an enabled job's cron fire time passed by `GBACKUP_MISSED_SCHEDULE_GRACE` (default 2 m) without a successful backup (cron evaluated in the client's timezone) |
| `freshness` | warn | no successful backup for `GBACKUP_BACKUP_FRESH_AFTER` (default 36 h) |
| `drift:missing` / `drift:disabled` / `drift:spec_mismatch` / `drift:extra` | error/warn | desired vs actual job mismatch |
| `disk` | error | a monitored path has < 10 % free |
| `log_error` | warn | recent Backuply error log lines |
| `restic` | error | restic check failed |

Optional delivery: set `GBACKUP_ALERT_WEBHOOK_URL` and newly appearing alerts are POSTed as JSON
(`{alert_count, alerts, sent_at}`) once per incident until resolved.

## 7. Hub HTTP API (all JSON under `/api/v1`, session cookie required unless noted)

- Auth: `POST /auth/login`, `POST /auth/logout`, `GET /auth/me`, `POST /auth/password`.
- Fleet: `GET /overview`, `GET /alerts`, `GET /stats/runs`, `GET /drift`, `POST /drift/refresh`, `GET /audit`.
- Clients & groups: `GET/POST /clients`, `PATCH/DELETE /clients/{id}`, `GET/POST /groups`, `DELETE /groups/{id}`.
- Servers: `GET/POST /servers`, `GET/PATCH/DELETE /servers/{id}`, `POST /servers/{id}/commands`, `POST /servers/{id}/bundle`.
- Templates & assignments: `GET/POST /templates`, `PATCH/DELETE /templates/{id}`, `GET/POST /assignments`,
  `PATCH/DELETE /assignments/{id}`, `POST /assignments/{id}/promote`.
- Commands & runs: `GET /commands`, `POST /commands/{id}/confirm`, `POST /commands/{id}/cancel`, `GET /runs`.
- Users: `GET/POST /users`, `PATCH/DELETE /users/{id}`, `POST /users/{id}/password`.
- Agent-facing (mTLS, `/agent/`): `POST /agent/v1/enroll` (one-time bundle token), `POST /agent/v1/sync` (send report +
  receive desired jobs/signed commands + next poll), `POST /agent/v1/commands/{id}/result`.
- Unauthenticated: `GET /healthz`; `GET /metrics` (Prometheus, Basic auth admin).

Machine-readable schemas: `proto/openapi.yaml` (agent protocol) and `proto/dashboard-openapi.yaml` (dashboard API).

## 8. Agent functions

1. **Enroll** — exchange the one-time bundle token for a client certificate signed by the hub CA.
2. **Poll** — `POST /agent/v1/sync` every `next_poll_seconds` (hub default 10 s): pushes the state report, receives
   desired jobs and signed commands.
3. **Verify** — commands must be whitelisted and carry a valid ed25519 signature over
   `id \n server_id \n type \n args \n issued_at`; `issued_at` is signed at dispatch.
4. **Execute** — runs Backuply CLI calls (argv, never a shell string) with timeouts; destructive commands only arrive
   after a human confirmed them in the hub.
5. **Report** — posts command result (status, exit code, output, optional run record) and refreshes the state when
   needed. Agent runs as root; the adapter is the only code that talks to Backuply.

## 9. Configuration quick reference

See README "Configuration" for the full table. Most-used variables:

- Hub: `GBACKUP_HUB_ADDR`, `GBACKUP_HUB_PUBLIC_URL`, `GBACKUP_HUB_SANS`, `GBACKUP_HUB_BIND`, `GBACKUP_ADMIN_USER`,
  `GBACKUP_ADMIN_PASSWORD`, `GBACKUP_KEK` (`GBACKUP_KEK_FILE`), `GBACKUP_DASHBOARD_ORIGIN`, `GBACKUP_POLL_SECONDS`,
  `GBACKUP_HEARTBEAT_AFTER`, `GBACKUP_BACKUP_FRESH_AFTER`, `GBACKUP_FAILED_ALERT_WINDOW`,
  `GBACKUP_MISSED_SCHEDULE_GRACE`, `GBACKUP_ALERT_WEBHOOK_URL`, `GBACKUP_COMMAND_TTL`.
- Compose: `GBACKUP_WEB_BIND`, `GBACKUP_DASHBOARD_BIND`, `GBACKUP_DASHBOARD_HOST`, `COMPOSE_PROFILES=tls` (Caddy HTTPS).
- Agent config (`/etc/gbackup/agent.json`, mode 0600): `server_id`, `hub_url`, `token`, `ca_cert_pem`,
  `agent_cert_pem`, `agent_key_pem`, `hub_public_key`, `protocol_version`.

## 10. Database tables

`clients`, `groups`, `servers` (inventory, accounts, destinations, restore_points, jobs, disk, license, warnings…),
`templates`, `assignments`, `commands`, `runs`, `audit_log`, `users`, `sessions`, `hub_keys` (encrypted signing seed,
CA key, hub key — AES-256-GCM under the KEK).

## 11. Notes and limits

- Drift `extra` for jobs with no matching template is informational (baseline Backuply jobs appear there until a template
  with the same `job_name` is assigned).
- Restores are limited to full/compressed archives found on the local destination; remote destinations fail closed.
- The dashboard session cookie requires HTTPS or `localhost`; on a public host use the Caddy `tls` profile
  (`https://<domain>`) or an SSH tunnel to `127.0.0.1:3000`.
- The systemd unit, Ansible playbook, SQLite fallback and Windows runtime are not verified on real hosts (see AGENTS.md).
