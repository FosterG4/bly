# GBackup — Backuply Fleet Hub + Agent

A multi-server management system for **Backuply Server** (cPanel/WHM, DirectAdmin, Webuzo) built as a **hub + pull agent**: each server runs a small Go agent that pulls desired state and reports actual state over outbound HTTPS. The hub does not need SSH or root access to the servers.

Architecture: declarative desired-state vs actual-state, isolated versioned Backuply adapter, signed commands, mTLS/token agent auth, append-only audit log, multi-tenant from day one.

```text
Hub (Go + PostgreSQL JSON API)  +  Next.js dashboard (web/)  +  Prometheus
   ^  agent pulls desired state every N seconds
   |
Agent on each server (Go static binary, systemd) --> Backuply CLI / Admin API on 127.0.0.1
   +-- reports actual state + command results to hub
```

## Repository layout

```
GBackup/
├─ agent/                 Go agent: config, mTLS client, ed25519 verification, executor, systemd unit
├─ hub/                   Go hub: migrations, store, keyring/mTLS, agent API, /api/v1 JSON API, reconcile/drift
│  └─ migrations/         PostgreSQL schema (goose-style forward SQL files)
├─ web/                   Next.js dashboard (App Router, TypeScript, Tailwind v4); proxies /api/v1/* to the hub
├─ adapter/backuply/      the ONLY package that talks to Backuply (CLI argv, Settings API, read-only SQLite, fake)
├─ proto/                 protocol v1 types + openapi.yaml (agent <-> hub) + dashboard-openapi.yaml (/api/v1)
├─ deploy/ansible/        provisioning skeleton
├─ scripts/               e2e.sh (hub + PostgreSQL + fake agent)
└─ bin/                   built binaries (gbackup-hub, gbackup-agent)
```

## Security model

| Concern | Implementation |
|---|---|
| Agent auth | mTLS client cert issued by the hub CA (CN = server_id) **or** enrollment token (`X-Agent-Token`, stored hashed). Both are revoked by re-issuing the bundle or disabling the server. |
| Command integrity | Hub signs every command with **ed25519** over `id\nserver_id\ntype\nargs\nissued_at_unix`; agent verifies signature, server binding, whitelist and freshness (≤15 min) before executing. |
| Command whitelist | `apply_template`, `backup_now`, `enable_job`, `disable_job`, `delete_job`, `refresh_license`, `update`, `settings_update`, `collect_state`, `restore_check`, `restore`. Anything else is rejected at hub enqueue and at agent verification. |
| Destructive actions | `update`, `apply_template`, `delete_job` and `restore` always need a second Confirm request (`awaiting_confirm` → `pending`), over the API and in the dashboard. Deleting a server in the dashboard asks you to type its name. |
| Dashboard auth | Server-side sessions (`__Host-gbackup_session` cookie: HttpOnly, Secure, SameSite=Strict; 30 min idle / 12 h absolute; revoked on logout and password change) with argon2id password hashes and login rate limiting. Roles: `viewer` (read), `operator` (`backup_now`, `restore_check`, `collect_state`, drift refresh), `admin` (everything). Enforced in the hub. `/metrics` keeps HTTP Basic. Cross-origin writes are refused unless the origin is in `GBACKUP_DASHBOARD_ORIGIN`. |
| Audit | `audit_log` is append-only, enforced by PostgreSQL triggers that reject UPDATE, DELETE and TRUNCATE. Logins, failed logins and every change record the real username. |
| Backuply API | API URL must be `https`, TLS verification always on (optionally a custom panel CA via `BACKUPLY_API_CA`), key intended to be restricted to `127.0.0.1` so only the co-located agent can call it. |
| Backuply SQLite | Read-only (`mode=ro&immutable=1`, `query_only`); never written. |
| Transport | TLS 1.2+ on hub; agent refuses `http://` hub URLs and validates the hub cert against the bundle CA. |
| Secrets at rest | Hub signing seed, CA key and hub TLS key are stored in `hub_keys` encrypted with AES-256-GCM under `GBACKUP_KEK`/`GBACKUP_KEK_FILE` (row name bound as AAD); a missing KEK stops startup. `GBACKUP_SIGNING_KEY` / `GBACKUP_TLS_DIR` supply keys from env/files instead of the DB. Agent bundle is mode `0600`. |

## Docker (one command)

```sh
docker compose up -d --build
```

That starts PostgreSQL, the hub (HTTPS on `127.0.0.1:8443`) and the Next.js dashboard on <http://localhost:3000>,
waits for health checks, and wires the dashboard to the hub over the compose network using the hub's internal CA
(the hub exports it to a shared volume through `GBACKUP_CA_CERT_FILE`).

- Login: **admin** / `gbackup-change-me-1234`. These defaults are for local development only — override
  `GBACKUP_ADMIN_USER`, `GBACKUP_ADMIN_PASSWORD` and `GBACKUP_KEK` through the environment or a gitignored `.env`.
- Bundles embed `GBACKUP_HUB_PUBLIC_URL` (default `https://127.0.0.1:8443`). A client that cannot reach the hub
  directly can use an SSH reverse tunnel: `ssh -N -R 127.0.0.1:8443:127.0.0.1:8443 root@client`.
- Host/port publishing defaults to loopback (`GBACKUP_HUB_BIND` / `GBACKUP_WEB_BIND` default `127.0.0.1`). On a remote
  host set `GBACKUP_HUB_BIND=0.0.0.0`, `GBACKUP_HUB_PUBLIC_URL=https://<host>:8443` and
  `GBACKUP_HUB_SANS=hub,<host>`. The dashboard session cookie is `__Host-` (Secure), so reach the dashboard through
  `localhost` (e.g. `ssh -N -L 3000:127.0.0.1:3000 root@host`) or HTTPS — not plain HTTP on a public IP.
- Alerts can be pushed to a webhook with `GBACKUP_ALERT_WEBHOOK_URL` (JSON POST on each newly appearing alert).
- Stop with `docker compose down` (add `-v` to delete the database and certificate volumes and start clean).
- **Add a server** in the dashboard (name, hostname/IP, panel, optional tags/notes) and copy the single install command
  it shows: `curl -fsSL <base>/install.sh | sudo bash -s -- --token=<one-time-token>`. The token is single-use and
  expires (`GBACKUP_INSTALL_TOKEN_TTL`, default 1h); regenerate it from the server page if needed. The installer checks
  OS/panel/Backuply, installs the agent as a systemd service and enrolls it (the token is exchanged for a client
  certificate; the agent then talks mTLS), and the dashboard turns **Online** by itself. Re-running a fresh command
  repairs/upgrades the same server. On the server, `sudo gbackup-agent-uninstall` (helper installed alongside the agent, no network needed) or `curl -fsSL <base>/install.sh | sudo bash -s -- --uninstall` removes the agent; the server page's **Agent setup / uninstall** dialog shows both commands with copy buttons at any time.
- Legacy/manual alternative: **Issue bundle** on the server page, copy the JSON to `/etc/gbackup/agent.json` (mode
  `0600`) and run the agent; it appears healthy in the dashboard within one poll interval.

### Dashboard on a domain (HTTPS, optional Caddy profile)

To serve the dashboard at `https://<domain>` instead of `http://localhost:3000`, point the domain's DNS A record at the
host, allow inbound 80/443 (Let's Encrypt HTTP-01) and 8443 (agents), and enable the `tls` compose profile:

```sh
GBACKUP_DASHBOARD_BIND=0.0.0.0 GBACKUP_DASHBOARD_HOST=dashboard.example.com \
GBACKUP_DASHBOARD_ORIGIN=https://dashboard.example.com \
docker compose --profile tls up -d --build
```

- Caddy (`docker/Caddyfile`) obtains and renews the certificate and proxies to `web:3000`; the web container stays
  bound to loopback. Put `COMPOSE_PROFILES=tls` in `.env` so plain `docker compose up -d` keeps it enabled.
- `GBACKUP_DASHBOARD_ORIGIN` (hub env) must include `https://<domain>` or cross-origin protection refuses dashboard
  writes (login included) with 403; keep `http://localhost:3000` in the list if you also use an SSH tunnel.
- The hub keeps serving agents on `:8443` with its internal CA.
- Caddy also routes `/install.sh` and `/install/*` to the hub, so the install command uses the public certificate
  (`GBACKUP_INSTALL_BASE=https://<domain>`); the hub CA is baked into `install.sh` for the agent download and reports.

Manual (non-Docker) development follows.

## Quick start (local development)

Start PostgreSQL in Docker (do not use a local Windows PostgreSQL service or a WSL-installed Postgres; Docker Desktop's WSL backend is fine):

```powershell
docker run -d --name gbackup-db -e POSTGRES_PASSWORD=postgres -e POSTGRES_USER=postgres -e POSTGRES_DB=gbackup -p 127.0.0.1:55432:5432 postgres:16
```

If the container already exists: `docker start gbackup-db`. To reset it: `docker rm -f gbackup-db` and run the command above again.

Build and run the hub:

```powershell
go build -o bin\gbackup-hub.exe .\hub
$env:DATABASE_URL = "postgres://postgres:postgres@127.0.0.1:55432/gbackup?sslmode=disable"
$env:GBACKUP_HUB_ADDR = "127.0.0.1:8443"
$env:GBACKUP_ADMIN_USER = "admin"
$env:GBACKUP_ADMIN_PASSWORD = "<at least 12 characters>"
$env:GBACKUP_KEK = "<64 hex chars: 32-byte key-encryption key>"
.\bin\gbackup-hub.exe
```

`GBACKUP_KEK` (or `GBACKUP_KEK_FILE`) is required on first start; it encrypts `signing_seed`, `ca_key` and `hub_key`
at rest in the `hub_keys` table. Keep a copy of the KEK outside the database. The hub has no HTML pages of its own:
`GBACKUP_ADMIN_USER` / `GBACKUP_ADMIN_PASSWORD` seed the first **admin** account on an empty `users` table (further
users and roles are managed in the dashboard). The JSON API is at `https://127.0.0.1:8443/api/v1/*`; `/healthz`,
`/agent/*` and `/metrics` are unchanged.

Run the dashboard (Next.js). `web/` proxies `/api/v1/*` to the hub over HTTPS and verifies the hub's internal CA:

```powershell
# export the hub CA once into web\certs\ca.crt
#   psql "$env:DATABASE_URL" -tAc "select value from hub_keys where name='ca_cert'"
cd web
pnpm install
$env:GBACKUP_HUB_URL = "https://127.0.0.1:8443"
$env:NODE_EXTRA_CA_CERTS = "$PWD\certs\ca.crt"
pnpm build          # rewrites bake GBACKUP_HUB_URL in, so build with the right URL
$env:GBACKUP_DASHBOARD_ORIGIN = "http://127.0.0.1:3000"   # set on the hub as well
pnpm start
```

Open <http://127.0.0.1:3000>. The hub also adds the dashboard origin to `GBACKUP_DASHBOARD_ORIGIN` (comma separated)
so its cross-origin cookies/writes are accepted. Agents always connect **directly** to the hub on :8443 with mTLS —
never through the Next.js server, and never disable TLS verification (`NODE_TLS_REJECT_UNAUTHORIZED=0` is not allowed).

### Onboard a server

1. **Clients**: create a client (tenant) and optional group.
2. **Servers**: register a server under the client.
3. On the server page click **Issue agent bundle** → download the JSON as `agent-<id>.json` (it is shown once, contains a private key, and re-issuing revokes the previous token and certificate).
4. On the Backuply server:
   ```bash
   install -m 0600 agent-<id>.json /etc/gbackup/agent.json
   install -m 0755 gbackup-agent /usr/local/bin/gbackup-agent
   cp gbackup-agent.service /etc/systemd/system/
   systemctl enable --now gbackup-agent
   ```
5. Within one poll interval the agent reports inventory (Backuply version, license, panel, disk, backup runs, errors) and the server turns **healthy**.
6. Create a template on **Jobs**, assign it to the group or server (optionally with a canary), confirm or apply drift changes on **Drift** / **Commands**, and watch results on **Runs**.

### Onboard a demo server without Backuply

Set `GBACKUP_AGENT_FAKE=1` when running the agent — it uses the in-memory fake adapter (job apply, backup-now, enable/disable all work), useful for trying the dashboard and for tests.

```powershell
$env:GBACKUP_AGENT_FAKE = "1"
.\bin\gbackup-agent.exe --config bin\agent-<id>.json
```

### Run with real Backuply CLI

The agent reads adapter configuration from environment variables (put them in `/etc/gbackup/agent.env`):

| Variable | Purpose | Default |
|---|---|---|
| `BACKUPLY_BIN` | backuply binary | `backuply` |
| `BACKUPLY_RESTIC_BIN` | restic binary | `restic` |
| `BACKUPLY_LOG_DIR` | Backuply log directory | `/var/backuply/logs` |
| `BACKUPLY_DATA_PATH` | backup data path (disk usage, backup-now `--local_backup_path`) | — |
| `BACKUPLY_SQLITE_PATH` | Backuply SQLite DB for read-only job discovery | — |
| `BACKUPLY_API_URL` / `BACKUPLY_API_USER` / `BACKUPLY_API_KEY` | Backuply Admin API (settings update via `act=settings`; jobs use `backuply --api` CLI) | — |
| `BACKUPLY_API_CA` | PEM CA for the panel certificate | system store |
| `BACKUPLY_RESTIC_REPO` / `BACKUPLY_RESTIC_PASSWORD` | restic integrity checks | — |

## Hub configuration

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | `postgres://postgres@127.0.0.1:55432/gbackup?sslmode=disable` | PostgreSQL DSN. With the Docker command above (password `postgres`), set `postgres://postgres:postgres@127.0.0.1:55432/gbackup?sslmode=disable` |
| `GBACKUP_HUB_ADDR` | `:8443` | HTTPS listen address |
| `GBACKUP_HUB_PUBLIC_URL` | `https://127.0.0.1:8443` | URL embedded in agent bundles; its host is added to the hub certificate |
| `GBACKUP_HUB_SANS` | — | Extra certificate names/IPs, comma separated (add the dashboard's `GBACKUP_HUB_URL` hostname here) |
| `GBACKUP_ADMIN_USER` | `admin` | Username of the bootstrap admin account (created only when `users` is empty) |
| `GBACKUP_ADMIN_PASSWORD` | **required** | Bootstrap admin password (min 12 characters); also Basic auth for `/metrics` |
| `GBACKUP_DASHBOARD_ORIGIN` | — | Comma-separated dashboard origins allowed to make cross-origin writes, e.g. `http://127.0.0.1:3000` |
| `GBACKUP_CA_CERT_FILE` | — | Write the hub CA certificate (PEM) to this path on startup, for co-located proxies (`NODE_EXTRA_CA_CERTS`) — used by the Docker stack |
| `GBACKUP_TRUSTED_PROXIES` | — | Comma-separated IPs/CIDRs whose `X-Forwarded-For` is trusted for the login rate limiter |
| `GBACKUP_COMMAND_TTL` | `24h` | Unconfirmed or undelivered commands expire after this |
| `GBACKUP_POLL_SECONDS` | `60` | Agent poll interval (min 10) |
| `GBACKUP_HEARTBEAT_AFTER` | `15m` | Agent considered offline and a `heartbeat` alert is raised after this silence (Docker compose sets `90s`) |
| `GBACKUP_BACKUP_FRESH_AFTER` | `36h` | Freshness alert threshold |
| `GBACKUP_FAILED_ALERT_WINDOW` | `24h` | A failed backup raises a `failed_backup` alert until this window passes or a later backup succeeds |
| `GBACKUP_MISSED_SCHEDULE_GRACE` | `2m` | Grace after an enabled job's cron fire time before a `missed_schedule` alert is raised |
| `GBACKUP_ALERT_WEBHOOK_URL` | — | POST newly appearing alerts as JSON to this URL (deduplicated until the alert resolves) |
| `GBACKUP_INSTALL_BASE` | `GBACKUP_HUB_PUBLIC_URL` | Public base URL for `/install.sh`, `/install/agent` and install reports (set it to the dashboard HTTPS domain behind Caddy) |
| `GBACKUP_INSTALL_TOKEN_TTL` | `1h` | Lifetime of a one-time install token |
| `GBACKUP_AGENT_BINARY` | — | Path to the linux agent binary served at `GET /install/agent` (the Docker image builds it into the hub image) |
| `GBACKUP_SIGNING_KEY` | DB `hub_keys.signing_seed` | 32-byte ed25519 seed (hex/base64) |
| `GBACKUP_TLS_DIR` | DB `hub_keys` | Directory with `ca.crt`, `ca.key`, `hub.crt`, `hub.key` |
| `GBACKUP_KEK` | **required** unless `GBACKUP_SIGNING_KEY` + `GBACKUP_TLS_DIR` are both set | 32-byte key-encryption key (64 hex or base64). Seals `signing_seed`, `ca_key`, `hub_key` in `hub_keys` with AES-256-GCM (`enc:v1:<nonce>:<tag>:<ct>`; row name bound as AAD). |
| `GBACKUP_KEK_FILE` | — | Path to a file holding the KEK (must not be group/world readable). Set only one of `GBACKUP_KEK` / `GBACKUP_KEK_FILE`. |

Key material at rest: private keys in `hub_keys` are encrypted with AES-256-GCM under the KEK; `ca_cert` and `hub_cert`
stay plain text (public). Existing plain-text secret rows are re-encrypted in place on startup. A wrong KEK fails
startup with a clear error. Rotating the KEK is manual: decrypt with the old KEK and re-seal with the new one; keep a
backup of the KEK separate from the database (the database alone cannot recover the keys).

## What the agent collects

From the documented Backuply CLI and read-only sources:

- `backuply -v` → version
- `backuply -l` → license type/status/licensee/validity
- `backuply --backup_status` → backup runs (user, job, type, status, started, size)
- `backuply --check_task_db` → task DB summary
- log tails of `error_log.log`, `admin_backup.log`, `admin_enduser_backup.log` → error lines
- disk usage of `BACKUPLY_DATA_PATH` and the log directory
- optional `restic snapshots --json` + `restic check` (interval default 6h)
- optional read-only SQLite job discovery
- panel detection (cPanel / DirectAdmin / Webuzo) and hostname/OS

## Commands and reconciliation

- **Desired state**: templates (`spec` = job_name, backup_method, backup_type, backup_server, backup_path, schedule/cron, users, exclude_paths, max_retries) assigned to a **group** (with optional **canary**: only the canary server receives the template until **Promote fleet-wide**) or to a **single server**.
- **Drift** (`job_drift`): `missing`, `disabled`, `spec_mismatch`, `extra`, `unsupported`. Recomputed on every agent sync, on assignment/promotion changes, every 30s in the background, and on demand from **Drift → Recompute drift** (or `POST /api/v1/drift/refresh`).
- **Dashboard pages**: Overview, Servers (detail tabs Overview/Jobs/Runs/Commands), Jobs (templates + assignments), Runs (filter + CSV export), Commands, Drift, Clients, Audit, Settings; light/dark themes, responsive sidebar, Ctrl+K search.
  - When a server's adapter lacks job support (`job_api` capability missing, e.g. old Backuply), missing jobs are reported as `unsupported` with an explicit reason instead of pretending to apply them.
- **Commands**: queued by an admin from the server page; dispatched on the agent's next sync inside a PostgreSQL transaction with `FOR UPDATE SKIP LOCKED`; signed at dispatch time over the exact compact JSON bytes; results recorded and a fresh state report ingested to reconcile drift immediately. Commands with no result after 30 minutes are marked failed.

### Backuply job CLI notes

**Verified on a live Backuply Server 1.3.8 (cPanel/WHM).** The CLI exposes the admin panel's job actions
through `backuply --api`, with JSON responses, so the agent does not need the HTTP Admin API for jobs:

| Operation | Command |
|---|---|
| List jobs | `backuply --api act=backup` → `list_autobackup_crons` keyed by record key |
| Create job | `backuply --api act=add_backup schedule_backup=1 backup_name=... type=... backup_method=... backup_server=... local_path=... all_users=1 schedule_type=daily minute=30 hour=2 day='*' month='*' weekday='*'` |
| Edit job | same as create plus `edit_backup_schedule=<record key>` |
| Enable / disable | `backuply --api act=backup update_status=1 do=1|0 schedule_id=<record key>` |
| Delete job | `backuply --api act=backup remove_schedule=1 delete_record=<record key>` |
| Run now | `backuply --api act=backup backup_now=1 backup_id=<record key>` |

Important details discovered:

- Inventory: accounts (`backuply --list_accounts --json`), destinations (local job paths + `backup_servers` from
  `--api act=backup`, name/type/location only — credentials are never copied into the report) and restore points
  (`backuply --list_accounts --user=U --json` per account). Restore points are re-listed at most every 60s
  (`Options.InventoryEvery`); jobs, accounts and runs refresh on every poll.
- Backuply identifies jobs by their **record key** (position in `/var/backuply/conf/backup.json`, re-indexed as a list after edits), **not** by `schedule_id`. The adapter resolves `job_name` → key by listing jobs first.
- `schedule_type` is `daily`, `weekly`, `monthly`, `hourly`, or `custom` with `minute/hour/day/month/weekday` cron fields; the `backup_scheme=1&daily=1&hrs=..&mins=..` form from the UI docs is rejected by the CLI with "must select at least one option".
- `backup_status --all --json` returns tasks grouped in `tasks.successful/failed/...` with unix timestamps; parsed into runs.
- `backuply -l` prints `Type`, `Expires (DD/MM/YYYY)`, `License IP` (no status line); the adapter derives Active/Expired from the expiry date.
- The documented manual backup CLI is `backuply --backup --user=USER --type=TYPE --admin_backup=1` (not `--enduser_backup` on cPanel; `--enduser_backup` is Webuzo-only).
- The HTTP Admin API on cPanel/WHM requires a **WHM session**: call WHM API 1 `create_user_session` (`user=root&service=whostmgrd`, via WHM API token), GET the returned `url` to obtain the cookie, then POST to
  `/cpsess<N>/cgi/backuply/index.php?api=json&act=<ACTION>` with `apiuser`/`apikey`. The panel URL is not `/backuply/index.php` on cPanel. An API token alone cannot call the plugin URL.

The adapter falls back to read-only SQLite job discovery when the CLI API is unavailable on older Backuply versions.

## Alerts & metrics

- Alerts: `heartbeat` (agent silent > `GBACKUP_HEARTBEAT_AFTER`; offline client), `never_seen`, `failed_backup` (newest
  backup run is a failure within `GBACKUP_FAILED_ALERT_WINDOW`), `missed_schedule` (enabled job's cron fire time passed
  without a successful backup after `GBACKUP_MISSED_SCHEDULE_GRACE`; cron is evaluated in the client's timezone from
  the UTC offset reported in inventory), `freshness` (no successful run in `BACKUP_FRESH_AFTER`), drift
  (`missing`/`disabled` etc.), `disk` below 10%, `log_error`, `restic`.
- Delivery: visible in the dashboard ("Needs action"), `GET /api/v1/alerts`, and optionally POSTed as JSON to
  `GBACKUP_ALERT_WEBHOOK_URL` when an alert newly appears (resolved alerts are forgotten so a recurrence notifies again).
- Prometheus endpoint: `/metrics` with `gbackup_servers_total`, `gbackup_server_heartbeat_age_seconds`, `gbackup_server_healthy`, `gbackup_disk_{total,free,used}_bytes`, `gbackup_drift_total`.

## Protocol

See [`proto/openapi.yaml`](proto/openapi.yaml) and [`proto/protocol.go`](proto/protocol.go).

- `POST /agent/v1/sync` — agent pushes `SyncRequest` (actual state report) and receives `SyncResponse` (desired jobs + signed commands + poll interval). Protocol mismatch → `426`.
- `POST /agent/v1/commands/{id}/result` — agent reports status, exit code, output, optional run record and fresh report. Only accepted when the command is `dispatched` and belongs to the caller.
- Auth: mTLS client certificate (CN = server_id) or `X-Agent-Token`. Disabled servers get `403`.

## Testing

```bash
go test ./...
go vet ./...
docker exec gbackup-db createdb -U postgres gbackup_e2e
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:55432/gbackup_e2e?sslmode=disable' \
  scripts/e2e.sh bin/gbackup-hub bin/gbackup-agent

cd web
pnpm lint
pnpm typecheck
pnpm test
pnpm build
pnpm audit --prod
```

`scripts/e2e.sh` sets a throwaway `GBACKUP_KEK` and needs an empty database. The dashboard's unit tests cover the
schedule builder, CSV formula-injection neutralization and shared UI states; the Playwright suite (`web/e2e`) needs a
running hub with `GBACKUP_DASHBOARD_ORIGIN=http://127.0.0.1:3000`, a Next.js server built with
`GBACKUP_HUB_URL` and `NODE_EXTRA_CA_CERTS` pointing at the hub CA, and for the full flow `GBACKUP_AGENT_BIN` pointing
at the fake-mode agent binary. Run it with `pnpm exec playwright test --project=chromium` from `web/`.

- `adapter/backuply`: parsing (version/license/backup_status table+JSON/task DB/log errors/restic), `CollectState` with injected executor, `BackupNow` exact argv, job apply/edit/delete/enable by record key, `restore_check` (unsafe filenames, symlinks, incremental unsupported, timeout is "not verified"), `restore` (real `backuply --restore`: local compressed archives only, remote/incremental fail closed, completion marker required), username validation, fake adapter.
- `agent`: command signature verification (valid, tampered args, wrong signer, non-whitelisted, wrong server, stale, missing hub key), config validation, `restore_check` and `restore` executor statuses.
- `hub`: ed25519 verify, CA + agent/server cert generation and chain verification, token hashing, canonical JSON, template spec validation, KEK sealing/opening and legacy upgrade, drift cron/exclude/retries comparison, audit append-only (UPDATE/DELETE/TRUNCATE), argon2id hashing, login rate limiting and cursor pagination.
- `web`: Next.js App Router dashboard (Overview, Servers, Jobs, Runs, Commands, Drift, Clients, Audit, Settings), `/api/v1/*` proxied to the hub with the hub CA verified via `NODE_EXTRA_CA_CERTS`, per-request CSP nonces, light/dark tokens.

End-to-end was verified with PostgreSQL in Docker (and earlier a local cluster), a TLS hub, an mTLS agent (fake adapter and a mock `backuply` binary): enrollment, inventory ingest, drift (`missing` → applied → cleared; `unsupported` for real adapter), two-step confirm for destructive commands, signed `apply_template`, `backup_now`, `update`, append-only audit rejection, 401 for unauthenticated sync. A real Backuply Server 1.3.8 (cPanel/WHM) on the dedicated dev test server was also verified for job apply/edit/delete, backup-now, `restore_check` and a real `restore` (2026-12-17: dashboard-driven `backup_now` + `restore` of account `betatestgdev`, archive restored and files verified on the host).

## Test server (development only)

A dedicated Backuply test server is documented in [`AGENTS.md`](AGENTS.md#test-server-development-only-never-production). It is for development only — never production — and its baseline job must be restored after testing.

## Ansible

See [`deploy/ansible/README.md`](deploy/ansible/README.md) and `provision-backuply.yml` (install Backuply, install the agent + systemd unit, deliver the bundle `0600`, optional local Settings API call).

## Limitations / next steps

- The dashboard has local accounts only (no SSO/OIDC). Keep it on a VPN or behind a reverse proxy when possible, and set `GBACKUP_TRUSTED_PROXIES` only when a proxy you control terminates TLS in front of the Next.js server. Sessions live in PostgreSQL and are revoked on logout/password change.
- Job commands use `backuply --api` (verified on 1.3.8); other versions are unverified.
- Backuply 1.3.8's CLI ignores per-user selection for scheduled jobs (`all_users`/`selected_users` are stored as `all`). A template with `users` set therefore reports apply as failed with a clear message instead of claiming success; use **Backup now** for one account, or a Backuply Account Filter (`account_filter` in the spec) instead. Per-account quotas/ownership and `backup_contains` are not exposed by the CLI job API.
- Bundles use `GBACKUP_HUB_PUBLIC_URL` — set it to the address agents can reach from their networks.
- Template drift comparison covers schedule (`cron` derived from `schedule`/`minute`/`hour`/`day`/`month`/`weekday`), `exclude_paths` (compared against Backuply `exclude_files`) and `max_retries` (against `retry_limit`) in addition to method/type/server/path/users/account filter.
- Restore: `restore_check` verifies the newest (or named) backup archive read-only (`tar tzf` + sidecar metadata). `restore` performs a real `backuply --restore` of a local, compressed backup archive into the live account (admin-only, `awaiting_confirm`). Remote-stored and incremental (restic/borg/rsync) backups are rejected by the adapter — not yet supported.
- Hub key material (`signing_seed`, `ca_key`, `hub_key`) is encrypted at rest with AES-256-GCM; the KEK comes from `GBACKUP_KEK` / `GBACKUP_KEK_FILE` (required unless the file-based `GBACKUP_TLS_DIR` / `GBACKUP_SIGNING_KEY` overrides supply the keys). See `REVIEW.md` for what remains.


## Alert notifications (Goal D)

The hub sends incident open, resolve, and repeat (critical, every
`GBACKUP_ALERT_REPEAT_AFTER`, default 30m, until acknowledged) to every
configured channel:

| Channel | Environment variables |
|---|---|
| Webhook (JSON) | `GBACKUP_ALERT_WEBHOOK_URL` |
| Telegram | `GBACKUP_ALERT_TELEGRAM_BOT_TOKEN`, `GBACKUP_ALERT_TELEGRAM_CHAT_ID` |
| Email (SMTP STARTTLS) | `GBACKUP_ALERT_EMAIL_TO`, `GBACKUP_ALERT_SMTP_ADDR` (host:587), `GBACKUP_ALERT_SMTP_USER`, `GBACKUP_ALERT_SMTP_PASS`, `GBACKUP_ALERT_SMTP_FROM` |

`GBACKUP_DASHBOARD_ORIGIN` supplies the dashboard link included in every message
(`<origin>/incidents`). Telegram and email messages include server, service,
reason, time and the dashboard link.

## Health URL for external uptime checks

The hub exposes `GET /healthz` (no auth) returning
`{"ok":true,"time":"..."}`; it is also proxied by Caddy at
`https://<dashboard-host>/healthz` (and direct on `https://<dashboard-host>:8443/healthz`).
Point an external uptime checker (UptimeRobot, BetterStack, etc.) at
`https://dashboard.example.com/healthz` and alert if it is not HTTP 200, because
the hub cannot alert when it is itself down. `/metrics` stays protected by
Basic auth (`adminAuth`).
