# GBackup review

Reviewed 2026-12-16. "Reproduced" means triggered against the original build with real PostgreSQL. Follow-up fixes and the new Next.js dashboard are described at the end.

## Fixed

| # | Severity | Problem | Fix | Evidence |
|---|---|---|---|---|
| 1 | Critical | Dashboard had no authentication: anyone could issue bundles (with private keys) and run commands on every server | Basic auth, required password, cross-origin protection, security headers | Reproduced |
| 2 | High | Two-step confirmation skipped by sending `confirm=yes` on creation | Always `awaiting_confirm` | Reproduced |
| 3 | High | `issued_at` set at creation, so commands older than 15 min were rejected | Set at dispatch; unconfirmed/undelivered commands expire after 24h | Reproduced |
| 4 | High | Hub certificate only valid for localhost, so remote agents failed TLS | Public URL host and `GBACKUP_HUB_SANS` added; re-issued with the same CA | Reproduced |
| 5 | High | Re-issuing a bundle did not revoke the old certificate | Current serial stored and checked | Reproduced |
| 6 | High | Two templates with the same job name made sync return 500 | Dedupe, reject at assignment, drift errors no longer block sync | Reproduced |
| 7 | High | A template could be assigned to another client's server | Ownership checks for templates, groups and canary | Reproduced |
| 8 | High | Deleting the canary server released the rollout to the whole group | Rollout pauses instead | Reproduced |
| 9 | High | systemd `ProtectSystem`/`ProtectHome` would stop `backuply` writing under `/usr`, `/etc`, `/home` | Removed | systemd semantics, not run |
| 10 | Critical | Legacy dashboard: no login and open CORS, so any website could run commands on its servers | CORS removed, Host/Origin check | Code reading, type-check only |
| 11 | High | Legacy dashboard: API TLS verification off by default | On by default | Code reading |
| 12 | Medium | NUL byte in a log line made every sync fail | Agent input sanitized | Reproduced |
| 13 | Medium | Result endpoint accepted any status (e.g. `pending`, re-queuing it) and disabled agents | Validated, atomic update | Reproduced |
| 14 | Medium | Dashboard template error on a run without start time | Field added; pages render to a buffer | Reproduced |
| 15 | Medium | Server page always showed "offline" | Heartbeat computed | Reproduced |
| 16 | Medium | Blank backup path in the template form was rejected | Blank fields omitted | Reproduced |
| 17 | Medium | Failed job listing made apply create a duplicate schedule | Apply fails instead | Unit test |
| 18 | Medium | Invalid custom cron silently became a daily job | Rejected | Code reading |
| 19 | Medium | Restic failure never raised its alert | Summary always sent | Unit test |
| 20 | Medium | Update and backup-now killed after 2 minutes | Bounded by the agent's 10-minute command limit | Code reading |
| 21 | Medium | A lost result report was never retried | Retry with backoff | Code reading |
| 22 | Low | Log scan kept the oldest errors and read whole files | Newest, last 256 KiB | Unit test |
| 23 | Low | Ansible overwrote `agent.env` and could log secrets | `force: false`, `no_log` | Not run |
| 24 | Low | Malformed ids returned 500; group list showed UUIDs; no HTTP timeouts or body limit | Fixed | Partly tested |

## Upgrading

1. Set `GBACKUP_ADMIN_PASSWORD`; the hub will not start without it.
2. Set `GBACKUP_HUB_PUBLIC_URL` to the address agents use.
3. Add `basic_auth` to the Prometheus scrape config.
4. Rebuild all binaries (`make build`). The old `bin/` files are not included because they lack these fixes.
5. Install the new systemd unit, then `systemctl daemon-reload` and restart the agent.
6. Old agent bundles keep working. **Re-issue each one** to enable certificate revocation for that server.
7. If `GBACKUP_TLS_DIR` is set, all four files must now be readable.
8. The old server-rendered dashboard and `legacy/` are gone. Run the new dashboard in `web/` (see README), set `GBACKUP_DASHBOARD_ORIGIN`, and give Next.js `NODE_EXTRA_CA_CERTS` with the hub CA.

## Still open

Do these first:
- ~~Test on a real Backuply server, especially job apply/delete, backup-now and update.~~ Done on dev test server (Backuply 1.3.8): apply/create/edit/delete, backup-now and state reporting verified; update not run (would upgrade the test server).
- ~~Protect key material: CA key and signing seed are plain text in PostgreSQL.~~ Done: `signing_seed`, `ca_key`, `hub_key` are sealed with AES-256-GCM under `GBACKUP_KEK`/`GBACKUP_KEK_FILE`; hub refuses to start without it unless env/file overrides supply all keys.
- ~~Delete `legacy/` if unused.~~ Done: `legacy/` removed.

Later:
- ~~One shared admin login: no roles, SSO, logout or rate limiting.~~ Done: sessions, `viewer`/`operator`/`admin` roles, argon2id, login rate limiting, logout and password-change revocation; still no SSO/OIDC.
- The agent token never expires and is a full credential by itself; agent certificates last 2 years with no rotation.
- ~~No UI to edit or delete templates, assignments or clients.~~ Done: edit/delete for templates, clients, assignments; toggle assignment; delete group.
- ~~Drift ignores `schedule`, `exclude_paths` and `max_retries`.~~ Done: drift compares effective cron (from schedule/cron fields), exclude paths against `exclude_files`, and max_retries against `retry_limit`.
- `restic check` is limited to 2 minutes (false failures on large repos); `RESTIC_PASSWORD` is inherited by other child processes.
- ~~Some errors return raw database messages.~~ Done for `/api/v1`: errors use `{"error":{"code","message","fields"}}` and internal errors are logged, not returned.
- ~~Ansible runs the downloaded installer without a checksum.~~ Done: `backuply_installer_checksum` pinned (overridable) and Settings API task gated off by default.
- ~~Unused `BACKUPLY_ACT_*` panel API code can be removed.~~ Done.
- ~~Restore testing is only a non-destructive `restore_check` (archive listing + metadata); full restore to a sandbox is not implemented.~~ Done: `restore` command runs a real `backuply --restore` for local compressed backups (admin-only, two-step confirm, completion marker required); remote/incremental backups fail closed.
- ~~`restore_check` accepted path traversal and option-like filenames, and a timed-out `tar` looked corrupt.~~ Done: plain file name only (no separators, `..`, leading `-`), symlink/non-regular rejected, timeout reported as "not verified", incremental/non-tar backups `unsupported`.
- ~~Audit log could be `TRUNCATE`d.~~ Done: `0003_audit_truncate.sql` adds a `BEFORE TRUNCATE` trigger.
- ~~Drift cron defaults could disagree with adapter `toArgs`; hourly omitted hour/day/month/weekday.~~ Done and covered by table tests (blank schedule now equals the adapter's daily default).
- ~~Old HTML pages and static files existed.~~ Removed in phase 5; `/api/v1`, `/agent/`, `/healthz`, `/metrics` remain.

## How it was checked

- Original code: build, vet and tests passed.
- Fixed code: build, vet, tests, Windows and Linux ARM64 cross-builds, `scripts/e2e.sh`, and an upgrade from an old database with an old bundle.
- Go 1.26.8 was used. `modernc.org/sqlite` could not be downloaded, so an empty stand-in replaced it: **the SQLite fallback was not compiled against the real library or tested**. Run `go test ./...` once on your machine.
- Not tested: systemd, Ansible, Windows runtime, visual browser check (real Backuply 1.3.8 was verified on the dev test server; legacy was removed).


## Follow-up: dashboard API and Next.js console

- Added `0004_dashboard_api.sql` (`users`, `sessions`), argon2id password hashing, server-side sessions
  (`__Host-gbackup_session`, 30 min idle / 12 h absolute, revoked on logout and password change), login rate
  limiting, and role enforcement (`viewer` read, `operator` backup/restore-check/collect-state + drift refresh,
  `admin` everything) in the hub.
- Shared business rules now live in `hub/service.go` (validation, ownership, confirmation flow, audit with the real
  username); `/api/v1` handlers are thin wrappers. Errors use `{"error":{"code","message","fields"}}`; lists use
  cursor pagination (`limit` ≤ 200) and server-side filters; responses never include token hashes, certificate
  serials or hub keys.
- `/api/v1` is documented in `proto/dashboard-openapi.yaml`; TypeScript types in `web/src/lib/openapi.d.ts` are
  generated from it with `openapi-typescript` (the hand-written types in `types.ts` mirror it).
- Trusted dashboard origins (`GBACKUP_DASHBOARD_ORIGIN`) are accepted for cross-origin writes; all other
  cross-origin writes are refused.
- New Next.js 16.5.2 App Router dashboard in `web/`: Tailwind v4 CSS-variable tokens, light/dark themes, responsive
  sidebar, Ctrl+K search, login, Overview, Servers (detail tabs + actions), Jobs (templates/assignments + schedule
  builder + cron preview), Runs (filters + CSV with formula neutralization), Commands (queue/confirm/cancel + output
  panel), Drift, Clients, Audit, Settings. `/api/v1/*` is proxied with `rewrites`; the browser sees one origin.
  Agents keep connecting directly to the hub. Per-request CSP nonces with `frame-ancestors 'none'`, `nosniff`, HSTS.
  No `dangerouslySetInnerHTML`, no secrets in `NEXT_PUBLIC_*`, the bundle is returned once with `no-store` and is
  never stored in browser storage.
- API base `/api/v1`, `scripts/e2e.sh` rewritten against it (roles, pagination, filters, sessions, audit, drift,
  bundle rotation, canary gating, restore_check), unit tests in `hub/api_test.go`, `web/src/**/*.test.ts(x)` and
  Playwright specs in `web/e2e` (login/overview both themes, axe, full flow with fake agent and a real confirm step).
- Known gaps: no SSO/OIDC; `restore` only handles local compressed backups (remote/incremental refused); `web` build bakes `GBACKUP_HUB_URL`.
- Live verification (2026-12-16, Backuply 1.3.8 on the dev test server, real agent over a reverse tunnel):
  `restore_check` picked the **oldest** archive because `--list_accounts` is oldest-first; fixed to sort by
  date/filename and covered by a unit test. `backup_now` reported run status `triggered` though the CLI runs
  synchronously to completion; now reported as `completed`. The dashboard 14-day chart counts only `backup` and
  `backup_now` runs. Panel version (cPanel `/usr/local/cpanel/version`) and the OS release (`/etc/os-release`) are now
  collected (`panel_version` was always empty, `os` was `linux/amd64`). `ApplyJob` now re-reads the job after
  applying and fails when Backuply ignored `selected_users` (1.3.8 always stores `all`); the dashboard warns on the
  template form. The read-only SQLite fallback now has a test that builds a database and proves no journal/WAL
  file is created. systemd unit verified on the dev server (`systemctl enable --now`, polling, command execution).
