# AGENTS.md

Guide for AI coding agents working on GBackup. Read all of it before changing anything.

## 1. What this is

GBackup is the **master console for Backuply Server** on many hosts: add a server, paste one install command, then control Backuply, monitor the server and get told when something breaks.

```
Browser -> web/ (Next.js) -> hub (Go, /api/v1, PostgreSQL) <- agent (Go, root) -> Backuply
```

- The hub never connects to servers. Agents connect outbound.
- The dashboard only talks to the hub.
- **Treat every hub change as able to run root actions on the whole fleet.**

## 2. What to read, and what wins

| File | Use |
|---|---|
| `docs/GOALS.md` | Which goal to work on, in order |
| `docs/BACKUPLY_MASTER_SPEC.md` | Goal 1: Backuply control |
| `docs/SERVER_MONITORING_SPEC.md` | Goal 2: specs, metrics, history |
| `docs/SERVICE_HEALTH_SPEC.md` | Goal 3: failures, services, incidents |
| `docs/SECURITY.md` | Security instructions; read before changing hub, agent, dashboard, installer or protocol |
| `DESC.md` | How the current build behaves |
| `README.md` | Install and configuration |
| `REVIEW.md` | Open work |

Priority when they conflict: **safety rules in this file > specs > `DESC.md`**. If a spec seems to require breaking a safety rule, stop and ask.

Templates, drift, groups and canary rollout are out of scope for version 1. Do not extend them, and do not delete them unless asked.

## 3. How to work

1. Work on **one goal** at a time. Check what the code already does before building it again.
2. State a short plan before large changes.
3. Make small changes with tests. Do not mix refactoring or reformatting with features.
4. **Do not invent** Backuply commands, flags or API fields. Verify them and record them in `docs/backuply-capabilities.md`.
5. Ask before: adding a dependency or database, changing the agent protocol in an incompatible way, writing data a migration cannot undo, or touching anything outside the two test hosts.
6. Never claim something works if you did not run it.

## 4. Layout

| Path | Contents |
|---|---|
| `hub/` | HTTP handlers, JSON API (`/api/v1`), `/agent/*`, store/queries, migrations, certificates, sessions/auth, drift and alerts |
| `web/` | Next.js dashboard: App Router UI, proxies `/api/v1/*` to the hub, unit and Playwright tests |
| `agent/` | Config, hub client, signature verification, executor, systemd unit |
| `adapter/backuply/` | The **only** code that may talk to Backuply (CLI, Admin API, SQLite, fake) |
| `proto/` | Agent/hub protocol v1 and `openapi.yaml`; dashboard API in `dashboard-openapi.yaml` |
| `deploy/ansible/` | Provisioning |
| `scripts/e2e.sh` | End-to-end check with real hub, PostgreSQL and fake agent |

## 5. Commands

Requires Go 1.26.4+ and PostgreSQL. Run PostgreSQL in Docker (not WSL or a local Windows service):

```bash
docker run -d --name gbackup-db -e POSTGRES_PASSWORD=postgres -e POSTGRES_USER=postgres -e POSTGRES_DB=gbackup \
  -p 127.0.0.1:55432:5432 postgres:16
```

Build and test:

```bash
make build                 # bin/gbackup-hub, bin/gbackup-agent
go vet ./... && go test ./...
docker exec gbackup-db createdb -U postgres gbackup_e2e
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:55432/gbackup_e2e?sslmode=disable' \
  scripts/e2e.sh bin/gbackup-hub bin/gbackup-agent   # needs psql, curl, python3; port 8443 free
```

Run locally:

- Hub: set `DATABASE_URL`, `GBACKUP_ADMIN_PASSWORD` (12+ chars) and `GBACKUP_KEK` (64 hex chars).
- Dashboard: set `GBACKUP_DASHBOARD_ORIGIN=http://127.0.0.1:3000` on the hub, then
  `cd web && pnpm install && GBACKUP_HUB_URL=https://127.0.0.1:8443 pnpm build && NODE_EXTRA_CA_CERTS=<hub ca> pnpm start`
- Agent without Backuply: `GBACKUP_AGENT_FAKE=1 bin/gbackup-agent --config bundle.json --once`

## 6. Safety rules (never break)

### Access and web
1. `/healthz`, `/agent/`, the installer routes (`/install.sh`, `/install/*`) and `/api/v1/*` (session auth) are the only paths outside `adminAuth` (`hub/security.go`; Basic auth is for `/metrics` only). New agent routes must call `resolveAgent`; enrollment instead requires a valid one-time token. New `/api/v1` routes must enforce roles in the handler (`roleCanAdmin` / `roleCanWrite`).
2. State changes use `POST`, `PATCH` or `DELETE`. Cross-origin protection on `/api/v1` writes goes through `sameOriginAllowed` and `GBACKUP_DASHBOARD_ORIGIN`. Never allow arbitrary origins.

### Commands
3. Destructive commands are created as `awaiting_confirm`. Never accept a confirm flag on creation. For one-dialog actions in the UI, create the command, then call the confirm endpoint after the user confirms.
4. `issued_at` is set and signed at dispatch, not at creation. Sign the exact bytes sent.
5. A new command type must be added everywhere: `proto` (whitelist, destructive list), `hub/service.go`, agent executor, `web/src/components/command-dialog.tsx`, `openapi.yaml`.
6. The agent runs only whitelisted, signed commands with validated arguments. Run programs with argv, never a shell string.
7. Never disable TLS verification.

### Data and secrets
8. Destination passwords, keys and tokens are write-only: encrypted at rest and in command arguments, never returned by the API, never logged, redacted from command output.
9. Sanitize agent input (`sanitize`) before it reaches PostgreSQL. Validate enum fields.
10. Re-issuing a bundle or install token must revoke the previous token and certificate serial.
11. Never write to Backuply's SQLite files.
12. Never edit an applied migration. Add `hub/migrations/NNNN_name.sql`.
13. Never commit bundles, keys, tokens, `.env`, database directories or binaries.

### Existing fleet logic (keep while the code exists)
14. A client's templates, groups and servers never mix with another client's (`checkAssignment`).
15. One desired job per name per server: a direct assignment beats a group assignment.
16. `rollout_canary` stays gated until promoted, even if the canary server is deleted.

### Monitoring
17. Monitoring is read-only. The only exception is service restart: admin only, allowlisted, audited. Auto-restart is off by default.

## 7. Conventions

- Run `gofmt` on new files. Several older files are not formatted; reformat them only in a separate commit.
- Some files use CRLF. Keep each file's existing line endings.
- Add a test with every bug fix. Extend `scripts/e2e.sh` for anything that needs the database.
- UI must show loading, empty, error and offline states.

## 8. Definition of done

- [ ] `go vet ./... && go test ./...` passes
- [ ] Web unit and Playwright tests pass if `web/` changed
- [ ] `scripts/e2e.sh` passes if the hub, agent, protocol or database changed
- [ ] API schemas and docs are updated
- [ ] Changes that touch Backuply or the system were tried on the test server
- [ ] The test server baseline is restored

End each task with a summary: **changed**, **tested** (commands and results), **not verified**, **next**.

## 9. Not verified yet

The systemd unit, Ansible playbook, SQLite fallback and Windows runtime are not verified on real hosts.
Real Backuply 1.3.8 behaviour (job create/edit/delete, backup-now, state reporting) was exercised on the test server; re-verify after Backuply upgrades. Say so in your summary if your change depends on any of these.

## 10. Test server (development only, never production)

| Item | Value |
|---|---|
| IP / hostname | `172.237.86.234` / `hub.gdev.site` |
| Access | SSH `root@172.237.86.234` (key already installed on this workstation) |
| OS / panel | AlmaLinux 10.3, cPanel/WHM 11.138.0.42 (WHM ports 2087/2086), Softaculous installed |
| Backuply | Server 1.3.8, Premium licence (**expires 01/01/2027**), WHM plugin `/usr/local/cpanel/whostmgr/docroot/cgi/backuply/`, CLI `/usr/bin/backuply`, data `/var/backuply`, logs `/var/backuply/logs`, backup path `/backup` |
| Sample account | `betatestgdev` (full backups under `/backup`) |
| Baseline job | `Job 1 test`: full / compressed / local `/backup`, weekly Sunday 00:00, enabled (`backup.json` record key `0`) |
| Baseline job | `Job 2 test`: full / compressed / remote server id `1` (GDRIVE GAANG, `/backup/test1`), weekly Sunday 00:00, enabled (record key `1`) |

Rules:

- No production workloads or real customer data.
- Allowed: creating and deleting jobs, `backuply --backup`, restores, updates, and stopping web or database services to test alerts.
- **Ask the operator first** before rebooting or powering off. Never stop SSH or change the firewall.
- **Restore the baseline after testing**: remove test jobs, leave both baseline jobs enabled, start any service you stopped.
- `backuply --api act=backup` prints a `backup_servers` map with remote-storage credentials. Never paste its full output into the repository, issues, docs or chat. Keep only job records.
- Do not put API keys, WHM tokens, bundles, CA keys or agent private keys in the repository. Ask the operator, or create a key scoped to `127.0.0.1`.
- To test the real agent against a local hub, use an SSH reverse tunnel (remote `127.0.0.1:8443` to local hub).
- Remove test agent files (`/root/gbackup-agent`, `/etc/gbackup`), probe binaries and tunnels when done. Leave `/var/backuply` clean.

## 11. Dashboard test VPS (deployment host)

Runs db, hub and dashboard for testing. Not production; no customer data.

| Item | Value |
|---|---|
| IP / hostname | `172.104.173.44` / `dashboard.gdev.site` |
| Access | SSH `root@172.104.173.44` (key installed on this workstation) |
| Host | Ubuntu 24.04.5 LTS, 4 vCPU / 8 GB RAM / 146 GB free, Docker 29.10.2, Compose v5.8.1 |
| Checkout | `/opt/gbackup` (from <https://github.com/FosterG4/bly>, branch `main`) |
| Start / update | `cd /opt/gbackup && git pull && docker compose up -d --build` |
| Hub (agents) | `https://dashboard.gdev.site:8443`, TLS with the hub's internal CA |
| Dashboard | <https://dashboard.gdev.site>, Caddy (profile `tls`, `docker/Caddyfile`) on 80/443 to `web:3000` |
| Secrets | `GBACKUP_ADMIN_PASSWORD` and `GBACKUP_KEK` exist only in `/opt/gbackup/.env`. Never copy them anywhere. |
| Firewall | `ufw` inactive. Only 22, 80/443 and 8443 are meant to be reachable. |

Settings in `/opt/gbackup/.env`:

```bash
GBACKUP_HUB_BIND=0.0.0.0
GBACKUP_HUB_PUBLIC_URL=https://dashboard.gdev.site:8443
GBACKUP_HUB_SANS=hub,dashboard.gdev.site,172.104.173.44
COMPOSE_PROFILES=tls
GBACKUP_DASHBOARD_BIND=0.0.0.0
GBACKUP_DASHBOARD_HOST=dashboard.gdev.site
GBACKUP_DASHBOARD_ORIGIN=https://dashboard.gdev.site,http://localhost:3000,http://127.0.0.1:3000
GBACKUP_INSTALL_BASE=https://dashboard.gdev.site
```

- One-command installer: Caddy routes `/install.sh` and `/install/*` to the hub, which serves the script and the Linux agent binary built into the hub image. The agent uses `/agent/v1/enroll` and `/agent/v1/install-report`.
- The web container stays on `127.0.0.1:3000`. Never expose port 3000: the session cookie is `__Host-` (Secure).
- SSH fallback: `ssh -N -L 3000:127.0.0.1:3000 root@172.104.173.44`
- Agents connect directly to the hub on `:8443`; no tunnel is needed.
- Local alternative: `docker compose up -d --build` from a clean clone (see README).
- Run any test in vps