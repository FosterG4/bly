# GBackup: Backuply Master Console (Product Spec for AI Agents)

## 0. Read this first

**Goal:** one web dashboard that is the **master tool for Backuply Server** on all my servers. Anything I can do in the Backuply admin panel on one server, I must be able to do from this dashboard, for any server, without logging in to that server.

**This is NOT** mainly a monitoring, template or drift tool. `DESC.md` describes the current build. Reuse its good parts, but where the two documents conflict, **this spec wins**.

| Current build | Wanted |
|---|---|
| Client > group > server setup | Just **Add Server**. Tags/groups are optional. |
| Manual agent bundle | One **copy-paste install command** |
| Jobs managed through templates, assignments, canary | Create, edit, delete jobs **directly on a server** |
| Few commands (backup now, restore, etc.) | **All** Backuply admin functions |
| Destinations are read-only | Add, edit, test, delete backup servers |
| Restore only from local full/compressed archives | Restore and download from any destination Backuply supports |
| Separate queue and confirm step | Action runs at once; dangerous actions ask for confirmation in a dialog |

Templates, drift, groups and canary rollout are not part of version 1. Hide them; do not spend work on them.

## 1. Words used

- **Dashboard:** the web UI I use.
- **Hub:** the central API and database.
- **Server:** a machine I manage that runs Backuply (the "server client").
- **Agent:** small service on each server that runs hub requests locally.
- **Backup server / destination:** where Backuply stores backups (local, SSH, FTP, S3, etc.).
- **User / account:** a hosting account on the server (for example a cPanel user).
- **Dashboard user:** a person who logs in to this dashboard.

## 2. Main flow: add a server

1. I click **Add Server**.
2. I enter: name, hostname or IP, control panel (cPanel / DirectAdmin / Webuzo / auto-detect), optional tags and notes.
3. I click **Save**. The server appears with status **Waiting for agent**.
4. The dashboard shows one install command with a copy button:

   ```bash
   curl -fsSL https://HUB_DOMAIN/install.sh | sudo bash -s -- --token=ONE_TIME_TOKEN
   ```

5. I paste it on the server as root.
6. The installer checks the OS and panel, checks Backuply (if missing, asks whether to install it), installs the agent as a systemd service and enrolls it.
7. The dashboard changes to **Online** by itself and loads all data, with no page refresh.

Rules:
- The token works once and expires (default 1 hour). I can generate a new command.
- If install fails, the terminal and the dashboard both show the failed step and how to fix it.
- Running the command again repairs or upgrades the agent without creating a duplicate server.
- There is also an uninstall command.

## 3. Screens

**Global (all servers):** Home, Servers, Tasks, Alerts, Audit log, Settings.

**Home:** servers online/offline, tasks running now, failed tasks in the last 24 h, servers with no recent good backup, low disk.

**Server page tabs:**

| Tab | Show | Actions |
|---|---|---|
| Overview | status, OS, panel, Backuply version, license, disk, last and next backup | Refresh, refresh license, update Backuply, repair |
| Users | all accounts, status, last backup, number of backups | Search, backup now (one or many), view backups |
| Backup Jobs | all jobs, schedule, destination, last result | Create, edit, clone, enable, disable, delete, run now |
| Backup Servers | all destinations | Add, edit, test connection, delete, sync backups from remote |
| Backups | every restore point; filter by user, date, type, destination | Restore, download, delete |
| Tasks | running, queued, completed, failed, cancelled | Watch progress, read log, stop, retry |
| Account Filters | all filters | Add, edit, delete |
| Settings | general settings and end-user backup settings | Edit and save |
| Logs | Backuply error, backup, restore, download and sync logs | Search, follow live, download |

## 4. Features and acceptance criteria

### 4.1 Backup jobs
- The form has the same fields as Backuply's own "Add Backup Job": name, destination, path, method, full or partial and what to include, users (all, selected, filtered), schedule (including custom cron), retention, retries, excludes, notifications, enabled.
- After saving, the dashboard reads the job back from the server and shows what was really saved.

### 4.2 Backup servers
- Type list comes from what the installed Backuply version supports. Each type shows its own fields.
- **Test connection** must pass before save.
- Passwords and keys are **write-only**: send them to the server, never show or log them. Empty field on edit means keep the old value.

### 4.3 Start backup
- Start for one user, many users or all users, or run an existing job.
- A task appears immediately with live progress and log.

### 4.4 Restore
- Steps: choose server > user > restore point > what to restore > confirm.
- Support what Backuply supports: full, home/files, databases, database users, email accounts, domains, cron jobs, FTP accounts.
- The confirm dialog shows server, user, date and what will be overwritten. I type the username to confirm.
- A restore is successful only if Backuply reports it completed.

### 4.5 Download
- I click **Download** on a backup and get the file in my browser.
- The agent prepares the archive and streams it through the hub over its own outbound connection. Opening a port on the server is not needed.
- Large files: show progress, support resume, do not load the whole file into memory.
- Links expire. Temporary files are deleted afterwards. Check free disk before preparing.

### 4.6 Tasks
- Status: queued, running, succeeded, failed, cancelled, timed out.
- Show server, type, user, job, start time, duration, progress, who started it, error message and full log.
- Include tasks started by Backuply schedules or its own panel, not only ones started from the dashboard.

### 4.7 Settings
- Show current values from the server. Save only changed values, then read back to verify.

## 5. Extras (added suggestions)

**Version 1**
- Live updates (running tasks refresh within 2 to 3 seconds).
- Alerts for offline server, failed backup, missed schedule, low disk, license problem. Send by email, Telegram or webhook.
- Audit log: who did what, on which server, when, and the result.
- Dashboard roles: admin, operator (backup and view), viewer. Two-factor login, because this dashboard controls every server.

**Later**
- Bulk actions: create the same job or destination on many servers (copy a job from server A to B).
- Restore to a different server (migration), if Backuply supports it for that backup.
- Scheduled restore test to prove backups can be restored.
- Agent auto-update with signed releases and rollback.
- Daily or weekly report.

## 6. Architecture

```
Browser -> Dashboard (Next.js) -> Hub (Go API + PostgreSQL) <- Agent (Go, root) -> Backuply
```

- Keep the existing stack.
- The **agent connects out** to the hub. Use a persistent connection (WebSocket or long poll) so actions start at once.
- The agent accepts only a fixed list of signed operations with validated arguments. **No free shell command** from the dashboard. Never build shell strings.
- Keep TLS with client certificates and signed commands. This should be automatic and invisible to me.
- Backuply on the server is the **source of truth**. The hub only caches. Changes made in Backuply's own panel must appear in the dashboard.
- Show "last updated" time. For an offline server, show cached data and disable actions.
- Only one destructive task per server and user at a time.

## 7. Backuply integration rules (important)

1. **Do not invent commands, flags or API fields.**
2. Before coding a feature, confirm how Backuply does it: official docs, then the installed Backuply on a test server.
3. Record it in `docs/backuply-capabilities.md`: feature, CLI or API call, arguments, sample output, Backuply version, verified yes/no.
4. If a feature has no safe CLI or API, report that to me. Do not fake it in the UI and do not write directly to Backuply's database without my approval.
5. Put all Backuply calls in one adapter module in the agent.

Starting points:
- https://backuply.com/docs/api/backuply-admin-api
- https://backuply.com/docs/developers/cli
- https://backuply.com/docs/admin-panel/add-backup-job
- https://backuply.com/docs/admin-panel/add-backup-server
- https://backuply.com/docs/admin-panel/restore-and-download-backups
- https://backuply.com/docs/how-tos/restore-backup-with-cli

## 8. Build order

Each phase must work on a **real test server** before the next one starts.

1. **Capability check:** fill `docs/backuply-capabilities.md` for every feature in sections 3 and 4.
2. **Add server:** form, install command, agent, online status.
3. **Read everything:** overview, users, jobs, destinations, backups, tasks, settings, logs.
4. **Backup:** destinations, jobs, backup now, live tasks.
5. **Restore and download.**
6. **Settings, filters, maintenance actions.**
7. **Alerts, roles, 2FA, audit.**

Start with cPanel. Add DirectAdmin and Webuzo after.

## 9. Definition of done

On a fresh cPanel server with Backuply, using only the dashboard after pasting the install command, I can:

- [ ] see the server online with its users and existing data
- [ ] add a remote backup server and test it
- [ ] create a backup job
- [ ] start a backup and watch it finish
- [ ] see a failed task with a clear reason
- [ ] restore an account
- [ ] download a backup and open the archive
- [ ] change a setting and see it in Backuply's own panel

Mock data or a successful API response alone does not count as done.
