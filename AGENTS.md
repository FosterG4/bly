# AGENTS.md

Guide for AI coding agents working on GBackup.

## What this is

A hub and pull-agent system that manages Backuply Server on many hosts.
The hub (Go, PostgreSQL, JSON API `/api/v1`) never connects to servers; the dashboard lives in `web/` (Next.js) and only talks to the hub.
Each agent (Go, runs as **root**) polls the hub, reports state and runs signed commands.
Treat every hub change as able to run root actions on the whole fleet.

## Layout

| Path | Contents |
|---|---|
| `hub/` | HTTP handlers, JSON API (`/api/v1`), `/agent/*`, store/queries, migrations, certificates, sessions/auth, drift and alerts |
| `web/` | Next.js dashboard: App Router UI, proxies `/api/v1/*` to the hub, unit + Playwright tests |
| `agent/` | Config, hub client, signature verification, executor, systemd unit |
| `adapter/backuply/` | The **only** code that may talk to Backuply (CLI, Admin API, SQLite, fake) |
| `proto/` | Agent/hub protocol v1 and `openapi.yaml`; dashboard API in `dashboard-openapi.yaml` |
| `deploy/ansible/` | Provisioning |
| `scripts/e2e.sh` | End-to-end check with real hub, PostgreSQL and fake agent |

## Commands

Requires Go 1.26.4+ and PostgreSQL. Use Docker for PostgreSQL (not WSL or a local Windows service):

```bash
docker run -d --name gbackup-db -e POSTGRES_PASSWORD=postgres -e POSTGRES_USER=postgres -e POSTGRES_DB=gbackup \
-p 127.0.0.1:55432:5432 postgres:16
```

```bash
make build                 # bin/gbackup-hub, bin/gbackup-agent
go vet ./... && go test ./...
docker exec gbackup-db createdb -U postgres gbackup_e2e
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:55432/gbackup_e2e?sslmode=disable' \
  scripts/e2e.sh bin/gbackup-hub bin/gbackup-agent   # needs psql, curl, python3; port 8443 free
```

Run the hub locally: set `DATABASE_URL`, `GBACKUP_ADMIN_PASSWORD` (12+ chars) and `GBACKUP_KEK` (64 hex chars). Set `GBACKUP_DASHBOARD_ORIGIN=http://127.0.0.1:3000` when using the Next.js dashboard (`cd web && pnpm install && GBACKUP_HUB_URL=https://127.0.0.1:8443 pnpm build && NODE_EXTRA_CA_CERTS=<hub ca> pnpm start`).
Run an agent without Backuply: `GBACKUP_AGENT_FAKE=1 bin/gbackup-agent --config bundle.json --once`.

## Rules that must not be broken

1. Everything except `/healthz`, `/agent/`, and the session-authenticated `/api/v1/*` sits behind `adminAuth` (`hub/security.go`: Basic auth for `/metrics` only now). New agent routes must call `resolveAgent` themselves; new `/api/v1` routes must enforce roles in the handler (`roleCanAdmin`/`roleCanWrite`).
2. State changes use `POST` (JSON API uses `POST`/`PATCH`/`DELETE`). Cross-origin protection applies to `/api/v1` writes through `sameOriginAllowed`, trusting `GBACKUP_DASHBOARD_ORIGIN`; never weaken it to allow arbitrary origins.
3. Destructive commands are created as `awaiting_confirm`. Never accept a confirm flag on creation.
4. `issued_at` is set and signed at dispatch, not at creation. Sign the exact bytes sent.
5. A command type exists in `proto` (whitelist, destructive list), the hub JSON API (`hub/service.go`), the agent executor, the dashboard command dialog (`web/src/components/command-dialog.tsx`) and `openapi.yaml`. Update all of them.
6. A client's templates, groups and servers never mix with another client's. Check ownership in the handler (`checkAssignment`).
7. One desired job per name per server: direct assignment beats group assignment.
8. A canary rollout (`rollout_canary`) stays gated until promoted, even if the canary server is deleted.
9. Sanitize agent input (`sanitize`) before it reaches PostgreSQL; validate enum fields.
10. Re-issuing a bundle must revoke the previous token and certificate serial.
11. Execute external programs with argv, never a shell string. Never disable TLS verification.
12. Never write to Backuply's SQLite files.
13. Never edit an applied migration. Add `hub/migrations/NNNN_name.sql`.
14. Never commit bundles, keys, `.env`, database directories or binaries.

## Conventions

- Run `gofmt` on new files. Several older files are not formatted; reformat them only in a separate commit.
- Some files use CRLF line endings. Keep each file's existing endings.
- Add a test with every bug fix; extend `scripts/e2e.sh` for anything that needs the database.

## Not verified yet

The systemd unit, the Ansible playbook, the SQLite fallback and the Windows runtime are not verified on real hosts.
Real Backuply 1.3.8 behaviour (job create/edit/delete, backup-now, state reporting) was exercised on the dev test
server below; re-verify after Backuply upgrades. Say so in your summary if your change depends on any of these.
See `REVIEW.md` for open work.

## Test server (development only, never production)

A **dedicated Backuply test server is available for this project's development only**. It is not a production
host and must not be used for anything other than testing GBackup / Backuply changes.

| Item | Value |
|---|---|
| IP / hostname | `172.237.86.234` / `hub.gdev.site` |
| Access | SSH `root@172.237.86.234` (key already installed on this workstation) |
| OS / panel | AlmaLinux 10.3, cPanel/WHM 11.138.0.42 (WHM ports 2087/2086), Softaculous installed |
| Backuply | Server 1.3.8, Premium licence (expires 01/01/2027), WHM plugin at `/usr/local/cpanel/whostmgr/docroot/cgi/backuply/`, CLI `/usr/bin/backuply`, data `/var/backuply`, logs `/var/backuply/logs`, backup path `/backup` |
| Sample account | `betatestgdev` (full backups under `/backup`) |
| Baseline job | `Job 1 test` — full / compressed / local `/backup`, weekly Sunday 00:00, enabled (`backup.json` record key `0`) |
| Baseline job | `Job 2 test` — full / compressed / remote backup server id `1` (GDRIVE GAANG, `/backup/test1`), weekly Sunday 00:00, enabled (record key `1`) |

Rules for using it:

- **Never** use this server for production workloads, real customer data, or anything other than development/testing.
- Treat it as disposable: creating/deleting jobs, running `backuply --backup`, restoring, updating and other
  destructive tests are allowed here.
- **Restore the baseline after testing**: remove any test jobs you created and leave `Job 1 test` and `Job 2 test`
  enabled as weekly Sunday 00:00 (plus any extra jobs/backups you are explicitly testing).
- `backuply --api act=backup` prints a `backup_servers` map that includes remote-storage credentials (e.g. GDrive
  tokens). Never paste its full output into the repository, issues or docs — only the job records.
- Do not put API keys, WHM API tokens, bundles, CA keys or agent private keys into the repository or docs — request
  them from the operator / create a scoped key restricted to `127.0.0.1` for agent use.
- The hub cannot reach the server directly (the agent pulls outbound); to test the real agent against a local hub,
  use an SSH reverse tunnel (remote `127.0.0.1:8443` → local hub) and remove the tunnel/agent files afterwards.
- Remove the agent binary/config (`/root/gbackup-agent`, `/etc/gbackup`) and any probe binaries when done; leave
  `/var/backuply` in a clean state.

## Dashboard test VPS (deployment host)

A dedicated Ubuntu VPS hosts the GBackup stack (PostgreSQL + hub + dashboard) for this project's testing. It is **not**
production; treat it as disposable and do not store customer data on it.

| Item | Value |
|---|---|
| IP / hostname | `172.104.173.44` / `dashboard.gdev.site` |
| Access | SSH `root@172.104.173.44` (key installed on this workstation) |
| Host | Ubuntu 24.04.5 LTS, 4 vCPU / 8 GB RAM / 146 GB free, Docker 29.10.2 + Compose v5.8.1 |
| Repo checkout | `/opt/gbackup` (cloned from <https://github.com/FosterG4/bly>, branch `main`) |
| Start / update | `cd /opt/gbackup && git pull && docker compose up -d --build` (one command starts db + hub + dashboard) |
| Hub (agents) | `https://dashboard.gdev.site:8443` — published on `0.0.0.0:8443`, TLS with the hub's internal CA (embedded in agent bundles). Set in `/opt/gbackup/.env`: `GBACKUP_HUB_BIND=0.0.0.0`, `GBACKUP_HUB_PUBLIC_URL=https://dashboard.gdev.site:8443`, `GBACKUP_HUB_SANS=hub,dashboard.gdev.site,172.104.173.44` |
| Dashboard | <https://dashboard.gdev.site> — Caddy (compose profile `tls`, `docker/Caddyfile`) terminates Let's Encrypt TLS on public ports 80/443 and proxies to `web:3000`; the web container stays bound to `127.0.0.1:3000`. `/opt/gbackup/.env` sets `COMPOSE_PROFILES=tls`, `GBACKUP_DASHBOARD_BIND=0.0.0.0`, `GBACKUP_DASHBOARD_HOST=dashboard.gdev.site` and `GBACKUP_DASHBOARD_ORIGIN=https://dashboard.gdev.site,http://localhost:3000,http://127.0.0.1:3000` (the localhost entries keep the SSH-tunnel fallback `ssh -N -L 3000:127.0.0.1:3000 root@172.104.173.44` working) and `GBACKUP_INSTALL_BASE=https://dashboard.gdev.site` (one-command installer: Caddy routes `/install.sh` and `/install/*` to the hub, which serves the script, the linux agent binary built into the hub image, and `/agent/v1/enroll` + `/agent/v1/install-report`). Never expose port 3000 directly: the session cookie is `__Host-` (Secure). |
| Secrets | `GBACKUP_ADMIN_PASSWORD` and `GBACKUP_KEK` are only in `/opt/gbackup/.env` on the VPS (gitignored). Never commit them or paste them into docs. |
| Firewall | `ufw` is inactive; only 22 (SSH), 80/443 (Caddy ACME + dashboard HTTPS) and 8443 (hub for agents) are intended to be reachable from outside. |

Notes:

- Agents connect **directly** to the hub on `:8443`; no SSH tunnel is needed when the client can reach the VPS.
- The still-valid local option is the same `docker compose up -d --build` from a clean clone on a workstation (see
  README "Docker (one command)"); the VPS differs only by the env vars listed above.
- Underlying test client (WHM/cPanel + Backuply) stays `172.237.86.234` (see the section above).
