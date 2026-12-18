# GOALS_NEXT.md: Next Round of Goals for AI Agents

Follows `GOALS.md`. Give the agent **one goal at a time**, in this order. Read `AGENTS.md` and `SECURITY.md` first; they win over anything here.

## Rules for every goal

- Check what the code already does before building anything.
- Do not invent Backuply commands. Verify on the test server and record in `docs/backuply-capabilities.md`.
- Ask the operator before: rebooting the test server, connecting a real cloud account (OAuth), adding a dependency, or breaking the agent protocol.
- Each goal ends with a summary: **changed, tested (commands and results), not verified, next**. Do not mark anything done that you did not run.

## Goal A: Stabilize

```
Make the project safe and clean before new features.
1. Test server: remove the temp FTP probe (/tmp/gbftp, port 2121) and any
   leftover test files. Ask me to reconnect GDRIVE GAANG (needs my cloud
   login), then check that Job 1 test uses backup server -1, Job 2 test
   uses id 1, and both are enabled weekly Sunday 00:00.
2. Run scripts/e2e.sh (migrations 0009-0013 and new commands are untested).
   Fix failures and extend it for incidents, downloads and monitoring.
3. Stop passing RESTIC_PASSWORD to child processes; add a test.
4. Move IPs, hostnames, account names and local paths out of REVIEW.md
   into a private file that git ignores. Keep REVIEW.md as status only.
Done when: go vet, go test, web tests and e2e all pass, and the test
server matches its baseline.
```

## Goal B: Security hardening

```
Read SECURITY.md section 4 and close the gaps, one by one, with tests.
- WHM cpsess session used for OAuth: shortest possible life, deleted right
  after use, never logged or stored in hub args.
- Agent tokens expire; agent certificates can be rotated without reinstall.
- Destructive commands expire a few minutes after confirmation; the agent
  rejects repeated or expired command IDs.
- Panel bridge: at agent start check the Backuply version; disable bridge
  features on unknown versions; add a test per bridge call.
- Agent-offline reachability check: configurable port, not fixed to 22.
- Two-factor login (TOTP) for admins, with recovery codes.
Done when each item has tests for the failure cases in SECURITY.md
section 5, and the summary lists any control you could not verify.
```

## Goal C: Backuply parity

```
Close the gaps against BACKUPLY_MASTER_SPEC.md, highest value first:
1. Restore from remote destinations (not only local archives).
2. Stop a running task (--terminate_task).
3. Selective restore: files, databases, email, domains, cron, FTP accounts.
4. Edit destination, Sync Backups (destructive, confirm), delete a backup,
   delete account filter.
5. Agent uninstall command; running the install command again must repair
   or upgrade without making a duplicate server.
For each: verify the Backuply call on the test server first and record it
in docs/backuply-capabilities.md; add the command everywhere AGENTS.md
rule 5 lists; destructive ones need confirm and admin. If no safe call
exists, stop and tell me.
Done when every item works from the dashboard on the test server and
the test server baseline is restored.
```

## Goal D: Alerts and service health

```
Finish SERVICE_HEALTH_SPEC.md.
- Notifications: Telegram and email besides webhook. Prove delivery of
  open, resolve and repeat (every 30 min until acknowledged) with a real
  receiver and keep the evidence.
- Auto-restart: off by default, per service, 3 tries per 10 minutes, then
  alert; admin only, allowlisted, audited.
- Services tab: log viewer with the last 50 lines.
- Global and per-server threshold editor.
- Hub health URL for an external uptime checker, and document it.
Done when a stopped service on the test server produces an incident and a
delivered alert within 1 minute, and resolves cleanly. Ask me before any
reboot test.
```

## Goal E: Verify and clean up

```
Prove the product works beyond one server.
- Add a second test server (ask me for one). Check that an agent cannot
  read or change another server's data.
- Measure agent CPU and RAM over 24 hours (target under 1% and 100 MB).
- Compare dashboard metrics with top, free, df and iostat on the same host.
- Download safety: check free disk before preparing, limit per user,
  delete files after use or expiry.
- Mark the Windows runtime and SQLite fallback unsupported, or remove them.
- Update REVIEW.md so goal status is honest: partial means partial.
Done when the measurements and test evidence are in the summary.
```
