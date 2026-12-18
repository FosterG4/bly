# Backuply capabilities — verified facts for the master console

Ground truth for what GBackup's adapter may call. **Rule (spec §7): never invent a command, flag or API field.**
Before coding a feature, confirm it here: official docs first, then the installed Backuply on the test server. If a
feature has no safe CLI/API, report it instead of faking it or writing to Backuply's database.

- **Probed on:** Backuply Server **1.3.8** (Premium), cPanel/WHM, `/usr/bin/backuply`, docs at backuply.com (some pages
  intermittently 502).
- **Last probe:** 2026-12-18 (CLI help output + read-only `--api` calls on the test host).
- **Legend:** ✅ verified live · 📄 documented/help text seen, not yet executed · ❓ unknown — must be probed or reported
  as unsupported before UI work.

## 1. Admin API via CLI: `backuply --api act=ACTION [params]`

`backuply --api -h` lists the CLI-accessible actions below (the HTTP Admin API exposes the same `act` names through the
panel URL with an API key; a WHM session is needed on cPanel).

| `act=` | Params (from `-h`) | Status |
|---|---|---|
| `backup` | none — returns `list_autobackup_crons`, `backup_servers`, `account_filters` | ✅ read (`list_autobackup_crons` is a **list** of records on 1.3.8; the adapter accepts list or dict). Extras used live: `update_status=1` (enable/disable job), `remove_schedule=1 delete_record=<record key>` (delete job). Job fields returned: `backup_contains, backup_method, backup_name, backup_scheme, backup_server, hour, local_backup_path, max_bg_process, minute, retry_limit, schedule_id, schedule_status, selected_users, skip_softaculous, slug, tech, type, weekly_schedule`. `backup_servers` includes credentials — never log or return it raw. |
| `add_backup` | `schedule_backup=1, backup_name, type (full/custom), backup_method, backup_server, backup_contains (list), exclude_files, local_path, all_users=1, account_filters, auto_backup_limit, backup_scheme=1, hrs, mins, daily=1, daily_days, daily_rotation, weekly=1, weekly_days, weekly_rotation, monthly=1, monthly_days, monthly_rotation` | ✅ create/edit verified live (existing adapter `ApplyJob`). Custom cron is passed via `cron`/`cron*` fields in the adapter — re-verify exact params for the master-console form before changing. |
| `backup_servers` | none — returns `backup_servers` (dict keyed by id) + `protocols` | ✅ list verified. Fields per server: `name, type, auth_type, backup_location, disk_limit_percent` (+ credentials — never return). Types (protocols): `ssh, softaws, ftp, sftp, dropbox, gdrive, onedrive` (7). Local (`-1`) is not in this map. |
| `add_backup_server` | `add_backup_server=1, name, type (softaws/ssh/ftp), backup_location, aws_endpoint, aws_region, aws_bucketname, aws_accessKey, aws_secretKey, username, hostname, password, port` | 📄 add/edit documented. **Test connection** and **delete** have no listed CLI action — ❓ (UI has them). |
| `users` | none — list cPanel users with home/uid/gid/domain/email/quota | ✅ read verified. |
| `settings` | `editsettings=1, soft_email, off_subject, off_message, del_users_backup_retention, time_format, disable_sysbackup_restore, max_bg_process_autobackup, backup_conn_retries`; docs also show `backup_data_path` | ✅ **read verified** (without `editsettings`): `--api act=settings` returns a settings dict incl. `soft_email, off, off_subject, off_message, timezone, gzip, language, from_email, download_storage_limit, max_allowed_packet, sftp_timeout`. CLI `act=settings editsettings=1` ❌ (`invalid_path`). ✅ **Panel HTTP bridge verified 2026-12-18**: POST `index.php?act=settings&api=json` with the form's 27 fields (`editsettings=Edit Settings`, valid `soft_email`/`from_email`, `sftp_timeout ≥ 60`, etc.) → `{"done":{"msg":"The settings were saved successfully"}}`; before/after `backuply --api act=settings` confirmed persistence on the test host (emails set to `admin@hub.gdev.site`, `gzip_level=6`, `max_allowed_packet=64`, `sftp_timeout=60`, `download_storage_limit=1024`). `GET act=settings&api=json` returns generic panel JSON, not settings; values must be built from current settings + form defaults. |
| `email` | `editemailsettings=1, mail (1=PHP/2=SMTP), mail_server, mail_port, mail_user, mail_pass` | ✅ **read verified** (no params): `--api act=email` returns `mail, mail_server, mail_port, mail_user, notify_via_slack/discord/custom/pushbullet, webhook_*` (redact `mail_pass` and `webhook_pushbullet_token`). 📄 write documented, not executed. |
| `tasks` | none — returns `{tasks: {actid: {...}}, num_res, cur_page, ...}` (`tasks` is a dict keyed by actid, not a list) | ✅ read verified — 50 tasks returned, `num_res` is the total (1319 on the test host); each task has `actid, uuid, user, action, action_txt, status_txt, status, progress, created, started, updated, ended, logs`. Source for the Tasks screen (includes panel/cron tasks). |
| `backup_history` | none — global history list (`history[]`: `actid, status, started, action, ended, action_txt, elapsed_time, users{…}`) | ✅ read verified. |
| `sync_backups` | `server_id` (CLI form: `--sync_backups --server_id=ID`) | 📄 not yet executed. |
| `add_account_filters` | `add=1, filter_name, type (user/domain/plan/reseller), condition (is/is_not/contains), user` (or domain/plan/reseller value) | 📄 write documented; read via `act=backup` → `account_filters` (empty on test host). Edit/delete semantics ❓. |

## 2. CLI commands (`backuply --help`)

Top-level commands confirmed on 1.3.8:

```
-v/--version  -l/--license  --refresh-license  --update  --upgrade --from=VER  --fix_permissions
--db_rebuild  --repair  --fix_ownership  --install_restic  --install_borg  --clean_backups
--delete_backups  --sync_backups  --list_accounts  --backup_status  --check_task_db
--terminate_task  --clear_old_downloads  --reset_cron  --clean_cache  --terminate_tasks
--encrypt_server_keys  --setup_chroot_env  --teardown_chroot_env  --import_settings
--backup  --restore  --directory_backup  --directory_restore  --download
--api act=ACTION  --enduser-api act=ACTION
```

Details from per-command `-h` (verified flags):

| Command | Usage / options | Status |
|---|---|---|
| `--backup` | `--user --type=full\|home\|databases\|mail\|data\|custom --admin_backup=1 [--backup_method=compressed\|incremental_rsync\|incremental_restic\|incremental_borg] [--backup_server=ID] [--backup_contains=panel_conf,home,databases,db_users,mail,ftp,cron,domain,certificates] [--local_backup_path] [--notes=BASE64] [--skip_softaculous_backup] [--exclude_files] [--remote_backup=1] [--rotation_limit] [--schedule_id] [--schedule_type] [--master_task] [--auto=1]` | ✅ full/compressed/local verified. ⚠️ `--backup --schedule_id=… --auto=1` alone created a task but the archive landed in `/var/backuply/data/backups/` and was removed — use the job's cron line (`cli.php --admin_enduser_backup …`) for run-now (see below and §2). |
| `--restore` | `--user --filename --type=full\|home\|databases\|mail\|data\|custom --admin_backup=1 [--backup_server] [--backup_method] [--restore_contains=panel_conf,home,databases,db_users,mail,ftp,cron,domain,certificates] [--local_backup_path] [--delete_existing] [--user_created] [--no_domain_conf] [--no_domain_dns] [--remote_restore=1] [--sel_restore=PATH(json)] [--master_task] [--initiator=root]` | ✅ full local compressed verified live (must print `Restore process completed`). Selective (`--sel_restore`), `--restore_contains`, remote restore ❓. |
| `--download` | `--user --filename --sel_download=PATH(json selection) [--admin_download=1] [--taskID=ID]` | ❌ **blocked on 1.3.8 (2026-12-18)**: usage requires `--sel_download=PATH`, a JSON selection file whose shape is undocumented (not in docs; panel uses HTTP AJAX `sel_download=1&download_selected=1&backup_filename=…`, not CLI). Probed `{"<archive>": ["./public_html/.htaccess"]}`, `{"<archive>":["public_html/.htaccess"]}`, `["public_html/.htaccess"]`, `{"<archive>":{"public_html/.htaccess":1}}`, `{"<archive>":["full"]}`, `["full"]`, `{"<archive>":["all"]}`, `{"<archive>":["public_html","backuply-data"]}` → all rc 255, `No Selected files found` / `DOWNLOAD ERROR :` and then a PHP fatal `Undefined constant "TECH" in /usr/local/backuply/includes/cli/download.php:104` (`includes/cli/download.php` is encoded/ionCube; 6,047 lines; `selection_download/` empty, no `/var/backuply/downloads` created, no `download.log`). Not safe/usable until the selection format is known or Backuply fixes the CLI. |
| `--directory_backup` / `--directory_restore` | admin-only `type=directories`, paths/excludes, method/tech, server, restore via `--sel_restore` | 📄 separate "directories" backup type stored in `backup_directories.json`. ❓ not yet in scope of screens. |
| `--list_accounts` | `--user=U` (that user's backups, oldest first), `--active`, `--orphaned`, `--json` | ✅ verified (`[{username,status,backups_count}]`, `[{filename,type,backup_method,date,tech,size,size_human}]`). |
| `--backup_status` | `--running --pending --failed --warnings --completed --all --count --recent --id=ID --user --limit --json` | ✅ `--all --json` verified: `{summary: {running, pending, failed, warnings, successful}, tasks: {<status>: [{actid, user, display_user, action, status, status_label, status_txt, progress, started, ended, started_formatted}]}}` — `tasks` is a dict by status, values are lists. `--id=ID` shows a task's reason/log — useful for task log view. |
| `--sync_backups` | `--server_id=ID` | ❓ verify (sync remote backups into local list). |
| `--terminate_task` | `--id=ACTID` | ❓ verify (stop a running task). |
| `--delete_backups` | for deleted users; `--force --retention_period=DAYS --force_repo_delete=1 --user --server_id --tech` | ❓ verify semantics; not "delete one backup". |
| `--clean_backups` | `--from=DATE --to=DATE [--only_count] [--force] [--force_repo_delete=1 --user --server_id --tech]` | ❓ verify. |
| `--fix_ownership` | `--user [--path --old_uid --old_gid]` | 📄. |
| `--check_task_db` | `[--limit=5G]` rotates task log DB | ✅ adapter calls it. |
| `--repair`, `--db_rebuild`, `--fix_permissions`, `--reset_cron`, `--clear_old_downloads`, `--clean_cache`, `--install_restic`, `--install_borg`, `--refresh-license`, `--update` | maintenance | `--refresh-license`, `--update`, `--check_task_db` are wired in the current adapter (📄/✅ per earlier live tests); the rest ❓. |

## 3. Storage and config files (read-only)

| Path | Contents | Note |
|---|---|---|
| `/var/backuply/conf/backup.json` | scheduled jobs (array; record key = index; `schedule_id` separate) | read-only; write only through Backuply |
| `/var/backuply/conf/backup_servers.json` | destinations incl. credentials | **never dump to logs/reports** |
| `/var/backuply/conf/panel_config.json` | panel info (timezone, servername, ns, home, storage) | read verified |
| `/var/backuply/conf/count.json` | counters `{users, backup_jobs, backups}` | read verified |
| `/var/backuply/conf/backup_directories.json` | directories-type jobs | 📄 |
| `/var/backuply/logs/` | `admin_backup.log`, `admin_enduser_backup.log`, `error_log.log`, `task_db.log`, `install_packages.log`, `cache_clean.log`, `signing.log` (seen now); docs also name restore/download/sync/restic-cache logs that appear when those run | read-only log tails (no CLI for logs). |
| `/var/backuply/selection_download/`, `selection_restore/` | JSON selection files passed to `--download --sel_download` / `--restore --sel_restore` | 📄 |
| `/backup/<archive>.tar.gz.json` | sidecar metadata (`type`, `backup_method`, `backup_location`, `backup_server`) | ✅ used by restore |

## 4. Feature matrix vs master spec (§3 screens, §4 features)

| Spec item | Backuply surface | Status / gap |
|---|---|---|
| Overview: version, license, disk | `backuply -v`, `-l`, filesystem | ✅ |
| Refresh, refresh license, update Backuply, repair | `--refresh-license`, `--update`, `--repair` | refresh/update wired ✅ earlier; `--repair` ❓ verify |
| Users list (+last backup, count) | `act=users` + `--list_accounts` | ✅ read |
| Backup Jobs list | `act=backup` | ✅ |
| Job create / edit | `act=add_backup` via command `save_job` (hub `sanitizeJobSpec` validates allowlisted fields/patterns; agent `ApplyJob` edits existing by name) | ✅ live 2026-12-18 from the dashboard dialog: **New job** `GB UI Test` created (WHM `act=backup` shows it; cron line `0 0 * * 0 … --schedule_type=custom --schedule_id=2vOBrnDw` added to `/etc/cron.d/backuply_admin_autobackups`) — note 1.3.8 stored `schedule_type=custom` with the cron `0 0 * * 0` even though `schedule_type=weekly`+fields were sent (same timing); **Edit** (cron `0 0 * * 0` → `0 1 * * 0`) → command succeeded `job "GB UI Test" updated (key 2)`; **Delete** (`delete_job` create+confirm) → succeeded `job "GB UI Test" deleted (key 2)`; baseline two jobs and two cron lines restored. Clone button prefills create dialog (round-trip of exotic fields unverified). |
| Job enable / disable | `act=backup update_status=1` | ✅ |
| Job delete | `act=backup remove_schedule=1 delete_record=<key>` | ✅ |
| Job clone | read job + `add_backup` with new name | ◑ dashboard Clone prefills the JobDialog from the job spec with a new name (create path); full field round-trip for exotic fields (account filters, custom types) unverified |
| Job run now | Backuply's own per-job cron line: `/usr/local/backuply/bin/php /usr/local/backuply/cli.php --admin_enduser_backup --backup=1 --auto=1 --type=… --backup_method=… --backup_server=ID [--local_backup_path=PATH] [--remote_backup=1] --max_bg_process=N --retry_limit=N --all_users=1 --rotation_limit=N --schedule_id=ID --schedule_type=TYPE` (written to `/etc/cron.d/backuply_admin_autobackups`) | ✅ verified live: replaying the line created `/backup/betatestgdev_backup_full_auto_2026-12-18_02-44-30.tar.gz` (rc 0). ⚠️ `backuply --backup --user=U --type=full --admin_backup=1 --schedule_id=… --auto=1` is NOT equivalent: task Completed but the archive went to `/var/backuply/data/backups/<user>/` and was removed, nothing in `/backup`. Wired as command `run_job` (adapter replays the validated cron line with argv, no shell; operator allowed) + Jobs tab **Run now** |
| Backup servers list + types | `act=backup_servers` (+ `protocols`) | ✅ list, ✅ 7 types |
| Destination add / edit | `act=add_backup_server` | 📄 not executed live yet |
| Destination **test connection** | UI button; not in `--api -h` | ❓ no documented CLI action — probe HTTP Admin API / report if none |
| Destination **delete** | UI trash; not in `--api -h` | ❓ same |
| Destination sync | `act=sync_backups server_id` / `--sync_backups --server_id` | ❓ verify |
| Backups (restore points) list | `--list_accounts --user=U --json` | ✅ |
| Restore (full) | `--restore … --admin_backup=1` | ✅ |
| Restore selective (home/db/mail/domains/cron/ftp/…) | `--restore --type/--restore_contains/--sel_restore` | ❓ verify each type on test account |
| Download backup | CLI `--download --user --filename --sel_download=<json>`; **panel HTTP bridge** GET `index.php?act=restore&download=1&filename=<archive>&server_id=<id>&user=<user>` | ✅ **verified 2026-12-18** via local WHM session bridge (`whmapi1 create_user_session user=root service=whostmgrd` → cookie login → GET with `/cpsess…/` prefix): 200 `application/download`, `Content-Disposition: attachment`, body is the archive (132,836 B, gzip). Implemented as `download_backup` command: agent fetches via bridge, uploads to hub spool (`POST /agent/v1/downloads/{id}`), admin downloads from dashboard (`GET /api/v1/downloads/{id}`). Also CLI works when given `--user`, `--filename` and selection JSON `{"user":"<u>","type":"full","selected_files":{"<archive>":"all"}}` in `selection_download/` → extracts to `data/downloads/<user>/tmp_/<type>/` (`status:1`). |
| Delete individual backup / bulk delete | UI action; no CLI command in help | ❓ probe; report if none |
| Tasks (incl. cron/panel tasks) | `act=tasks` (progress + logs), `--backup_status --id=ID` | ✅ read — agent collects newest 50 (dict keyed by actid, timestamps → RFC3339, logs ≤3000 chars), hub stores them, **Tasks tab** shows status/progress/logs |
| Stop task | `--terminate_task --id` | ❓ verify |
| Retry task | re-run action | depends on run-now/backup verbs |
| Account Filters | `add_account_filters` (add or edit per help), read via `act=backup` → `account_filters` | 📄 add/edit not executed; delete ❓ no CLI action listed |
| Settings (general + end-user backup settings) | `act=settings`, `act=email` (read without params; write with `editsettings=1` / `editemailsettings=1`) | ✅ read (Settings tab); ❌ write rejected by Backuply 1.3.8 validation — reported, not faked |
| Logs (error/backup/restore/download/sync) | files in `/var/backuply/logs` | ✅ agent reads tails of regular `*.log` files (allowlisted names, no symlinks, max 10 files × last 16 KiB / 200 lines); hub stores them; **Logs tab** with search + download. Observed files: `admin_backup.log, admin_enduser_backup.log, error_log.log, task_db.log, install_packages.log, cache_clean.log, signing.log`; restore/download/sync log names appear after those actions run |
| Add server + install command | GBackup side: hub `/install.sh`, one-time token, agent package as systemd unit; detect panel/OS and Backuply version | **new GBackup component** — install method for missing Backuply still to capture from official install docs |

## 5. Gaps to resolve before/while building (spec §7.4: report, don't fake)

1. **No CLI action in `--api -h` (reported to the operator — do not fake):** destination **test connection**,
   destination **delete**, single-backup **delete** / bulk delete, account-filter **delete**. The complete `--api -h`
   action list is `backup, add_backup, backup_servers, add_backup_server, users, settings, email, tasks,
   backup_history, sync_backups, add_account_filters` — no test/delete action exists. Only the panel UI (AJAX) has
   them. → Operator decision: (a) leave these out/disabled with a clear note, or (b) approve probing the panel AJAX
   endpoints (do not write Backuply's DB directly).
2. **Download mechanics (blocked, needs user decision):** `--sel_download=PATH` JSON shape is undocumented; 8 probe shapes all failed with `No Selected files found` then `Undefined constant TECH` in encoded `download.php:104`; the panel downloads via authenticated HTTP AJAX, not the CLI. Options: (a) ask Backuply support / capture panel download request JSON, (b) dashboard-side download of archives already on the server (local backups only, needs a new hub/agent transfer path), (c) skip per spec's "stop and tell me" rule.
3. ~~Run job now~~ **resolved**: replay Backuply's own generated cron line (`/etc/cron.d/backuply_admin_autobackups`, `cli.php --admin_enduser_backup --backup=1 --auto=1 --type=… --backup_method=… --backup_server=… … --schedule_id=<id> --schedule_type=<type>`); verified live creating the archive at the job destination. The `run_job` command reads the line for the job's `schedule_id`, validates every flag/value against an allowlist and executes it with argv.
4. **Selective restore:** verify `--type`/`--restore_contains`/`--sel_restore` on the test account per section 4.4.
5. ~~Settings read~~ **resolved**: `--api act=settings` and `--api act=email` without params return current settings
   (see §1); the agent collects them (allowlisted, secrets dropped) and the dashboard Settings tab shows them.
   **Settings write blocked on 1.3.8**: `act=settings editsettings=1` rejects every request with `invalid_path` —
   "Please enter valid retention period !" even with `del_users_backup_retention=30` and the full documented parameter
   set, plus a restricted-path check on `backup_data_path`. Needs the panel's real form field names (AJAX/HTML capture)
   or an official fix before the Settings tab can save values.
6. **Logs:** observed set `admin_backup.log, admin_enduser_backup.log, error_log.log, task_db.log,
   install_packages.log, cache_clean.log, signing.log`; download/sync/restore log names appear only after running them.
7. **Installer for missing Backuply:** capture the official install commands (cPanel/WHM, DirectAdmin, Webuzo) before
   writing the "install Backuply if missing" step of `/install.sh`.
8. **Plugin files are ionCube-encoded** — no source reading; everything must come from docs, `-h` output and live probes.

## 6. Verified evidence log (newest first)

- 2026-12-18 (WHM test host, live dashboard flow): Jobs → **New job** (`GB UI Test`, local `/backup`, full, compressed, weekly 00:00) → `save_job` succeeded; WHM listed the job and added cron line `0 0 * * 0 … --schedule_type=custom … --schedule_id=2vOBrnDw`. Jobs → **Edit** prefill `{name: GB UI Test, path: /backup, dest: -1, sched: custom, cron: 0 0 * * 0}` → changed cron to `0 1 * * 0` → `save_job` succeeded (`job "GB UI Test" updated (key 2)`). Cleanup via API create `delete_job` (`awaiting_confirm`) + `POST /api/v1/commands/{id}/confirm` 200 → succeeded (`job "GB UI Test" deleted (key 2)`); WHM final: `Job 1 test`/`Job 2 test` enabled, 2 cron lines (`5vEn2kLV`, `WOQLEMfK`).

- 2026-12-18 (WHM test host, read-only monitoring probe for Goal 2): host 4 cores KVM, 8 GB RAM; `/proc/stat` 4 cpu lines, `/proc/loadavg`, `/proc/meminfo` (available 6.8 GB), `/proc/diskstats` (`sda` 159.5G QEMU, `sdb` 512M), `/proc/net/dev` (`eth0`), `iostat -d -k` present `/usr/bin/iostat`, `smartctl` `/usr/sbin/smartctl`, `/proc/mdstat` no arrays, `lsblk -dno NAME,SIZE,ROTA,MODEL` (ROTA 0 on both), `systemd-detect-virt` = kvm; services `systemctl is-active`: httpd, mysqld, mariadb, cpanel, dovecot, exim, crond, sshd active; lsws, nginx, postgresql, postfix, named, pure-ftpd, proftpd inactive; 41 running service units; `ps -eo pid,pcpu,pmem,rss,comm` works.

- 2026-12-18 (WHM test host): `--download` probe — all 8 candidate `--sel_download` JSON shapes returned rc 255, stdout `No Selected files found` / `DOWNLOAD ERROR :`, and `/var/backuply/logs/error_log.log` recorded `FATAL : 1 Uncaught Error: Undefined constant "TECH" in /usr/local/backuply/includes/cli/download.php:104` (called from `download.php(1402): _exit(1)`). No download file was produced; `selection_download/` stayed empty; no `/var/backuply/downloads` dir. Panel theme source shows downloads go through AJAX (`sel_download=1&download_selected=1&backup_filename=…&user=…` → `selecetd_files_arr` JSON like `{"<filename>":["<item>"]}`), not the CLI.

- 2026-12-18 (WHM test host): run-now discovery — `/etc/cron.d/backuply_admin_autobackups` holds one line per job (`cli.php --admin_enduser_backup … --schedule_id=5vEn2kLV --schedule_type=weekly`). Running that line manually: rc 0, new archive `/backup/betatestgdev_backup_full_auto_2026-12-18_02-44-30.tar.gz`. Earlier `backuply --backup --user=betatestgdev --type=full --admin_backup=1 --schedule_id=5vEn2kLV --auto=1` created task 1541 Completed but its archive `/var/backuply/data/backups/betatestgdev/…` was `rm -rf`'d and `/backup` had nothing new — not a valid run-now.

- 2026-12-18 (WHM test host): `act=backup` → `list_autobackup_crons` is a list (`Job 1 test` schedule_id `5vEn2kLV`, `Job 2 test` `WOQLEMfK`, both `type=full`, `selected_users=all`, weekly `00 00 * * 0`). Run-now probe: `backuply --backup --user=betatestgdev --type=full --admin_backup=1 --schedule_id=5vEn2kLV --schedule_type=weekly --auto=1` → rc 0, `Full Backup process completed for the account betatestgdev`, new archive `/backup/betatestgdev_backup_full_2026-12-18_02-33-54.tar.gz`. `selection_download/` and `selection_restore/` were empty (no sample `--sel_download` JSON yet).

- 2026-12-18 (WHM test host, settings write probe — nothing changed): `--api act=settings editsettings=1 soft_email=…`
  → `{"error":{"invalid_path":"Please enter valid retention period !"}}`; same with
  `del_users_backup_retention=30 time_format=d/m/Y disable_sysbackup_restore=0 max_bg_process_autobackup=1
  backup_conn_retries=3`; with `backup_data_path=/var/backuply` → `"This is restricted path, please use different path !"`.
  Read-back still `soft_email=''`. Also verified `--api -h` action list has no test/delete actions.
- 2026-12-18 (WHM test host, read-only probes): `--api act=settings` (707 B settings dict), `--api act=email`
  (mail mode/server/port/user + notify/webhook flags, secrets masked), `--api act=tasks` (`tasks` dict of 50 by actid,
  `num_res=1319`), `--backup_status --all --json` (`summary` 4 failed / 37 successful; `tasks` dict by status with
  lists), `--api act=backup_servers` (`backup_servers` dict keyed by id; 1 server `GDRIVE GAANG` gdrive `/backup/test1`,
  `disk_limit_percent=95`; 7 protocols), `--download -h` (`--sel_download=PATH` mandatory), `--api -h` action list
  (no delete/test actions), `/var/backuply/conf` and `/var/backuply/logs` listings.
- 2026-12-18: `backuply --help` (full command list), `--api -h` action list, `--backup/-h`, `--restore -h`,
  `--download -h`, `--backup_status -h`, `--list_accounts -h`, `--sync_backups -h`, `--delete_backups -h`,
  `--clean_backups -h`, `--fix_ownership -h`, `--directory_backup -h`, `--directory_restore -h`, `--check_task_db -h`.
- 2026-12-18: read-only `act=tasks`, `act=users`, `act=backup_history`, `act=backup_servers` (protocols list),
  `act=backup` (job fields + `account_filters: []`); `panel_config.json`, `count.json`, `/var/backuply/logs` listing.
- 2026-12-17: live end-to-end on the same host (GBackup adapter): list jobs, add job (`add_backup`), enable/disable,
  delete job (`remove_schedule`), `backup_now` (3 in a row), `restore` full local compressed (checksums verified),
  `restore_check`, `--list_accounts` accounts/restore points, `--backup_status --all --json`, `--check_task_db`,
  license/version reads.


## Verified 2026-12-18: Backuply panel HTTP bridge (WHM session)
- Session: `whmapi1 create_user_session user=root service=whostmgrd --output=json` → `data.url` (`https://<host>:2087/cpsess…/login/`) + `data.cp_security_token` (`/cpsess…`). Follow the URL with cookies, then call `https://<host>:2087<token>/cgi/backuply/index.php?...`. Plain `/cgi/backuply/` without the `cpsess` path returns 401. Sessions are short-lived; mint per call and never log the URL/token.
- Panel actions are POST form-encoded to `index.php?act=<page>&api=json`; success JSON has `done.msg`.
- **Download**: GET `act=restore&download=1&filename=<archive>&server_id=-1&user=<user>` → 200 archive bytes (verified). The POST `sel_download=1&download_selected=1&backup_filename=…&user=…` only queues a background download (writes `selection_download/<archive>.json`, did not appear in `act=downloads` within 40 s).
- **Test connection**: POST `act=add_backup_server&edit_backup_server=1&conn_check=1` with `server_id`, `name`, `type`, `backup_location`, `disk_limit_percent` (creds stored server-side) → body starts `1` (success) / `0` (failed).
- **Delete destination**: POST `act=backup_servers&api=json` with `server_ids=<csv>` (plus `del_backup_servers=1` when the destination holds backups). Probe with id `9999` returned `done` idempotently; destination 1 untouched.
- **Settings save**: POST `act=settings&api=json` (see settings row above).
- Safety: bridge runs only inside the agent (root), fixed argv, token in memory only, TLS verified against `/var/cpanel/ssl/cpanel/cpanel.pem`, never returned to the hub.

- **Add destination (verified 2026-12-18)**: panel bridge `GET act=add_backup_server` → parse form `addbackupserver` → `POST act=add_backup_server&api=json` with `add_backup_server` fields (`name,type,hostname,port,username,password,backup_location,disk_limit_percent,...`). Live: added a temporary FTP destination (pyftpdlib on 127.0.0.1:2121) via dashboard Add backup server dialog → command `add_destination` succeeded, `Backup Server has been added successfully`; destination appeared after sync; deleted via dashboard `delete_destination` (confirm) → `Backup Server removed succesfully`; baseline destinations Local + GDRIVE GAANG intact. Note: panel `conn_check=1` for that FTP destination returned `0` even though the add check succeeded — `test_destination` works for GDRIVE GAANG (`1`, "connection succeeded") but FTP/SFTP test via `conn_check` needs more investigation (maybe stored-auth/password handling differs); reported honestly rather than faked.


## Goal 1 section 9 verification checklist (live on WHM test host + dashboard, 2026-12-17/18)
| Spec item | Dashboard surface | Evidence |
|---|---|---|
| Add server + one install command | Servers → Add server / install command + `/install.sh` | Onboarding E2E earlier; agent enrolled, hash verified |
| See all data | Overview + Monitoring + Jobs + Inventory + Tasks + Logs + Backups + Services tabs | Users/accounts, destinations, restore points, jobs, tasks with errors, logs, settings read, metrics |
| Add a backup server | Inventory → Destinations → Add backup server dialog (`add_destination`, panel add form bridge) | Live Playwright: added temp FTP destination → `add_destination succeeded`; destination appeared after sync; deleted after |
| Test a backup server | Destinations → Test (`test_destination`, `conn_check=1`) | Live Playwright on GDRIVE GAANG (id 1): `succeeded`, output `connection succeeded`. FTP temp case: Backuply `conn_check` returned `0` despite successful add — known panel quirk (reported) |
| Create a job | Jobs → New job / Edit / Clone (`save_job`, `sanitizeJobSpec`) | Live: created/edited/deleted `GB UI Test`, cron verified in WHM |
| Start a backup | Jobs → Run now (`run_job`, cron replay) | Live Playwright: archive `/backup/betatestgdev_backup_full_auto_2026-12-18_02-47-23.tar.gz` (132,836 B) |
| Read task errors | Tasks tab (`tasks` report) + Logs tab | Live: 41 tasks parsed with status/status_txt/logs; Logs tab search/tail verified |
| Restore an account | Backups → Restore (`restore` command, confirm) | Earlier restore command verified (`3fbd59ca…`) |
| Download a backup | Backups → Download (`download_backup` → hub spool → `/api/v1/downloads/{id}`) | Live Playwright: browser downloaded same archive, 132,836 B, gzip magic 1f8b |
| Change a setting | Settings / Command dialog → Update settings (`settings_update` via panel bridge) or Settings tab | Live: command `succeeded`, output `settings updated`; `backuply --api act=settings` persists admin@hub.gdev.site |

- **Cloud destination add/clone (probe 2026-12-18)**: Backuply 1.3.8 `act=add_backup_server&api=json` for `gdrive` always returns a redirect auth request (`{"redirect":"...&auth_req=1&auth_url=<provider consent URL>"}`) instead of creating the destination; the add form has no token field (`backup_servers` JS exposes `gdrive_token`/`gdrive_refresh_token` but posting them does not bypass auth). **Cloning an existing GDrive/Dropbox/OneDrive connection from Backuply's stored token is therefore not supported by Backuply 1.3.8** — a new cloud destination needs the OAuth consent flow. The clone_destination experiment was reverted; cloud connections must be made in Backuply's panel (or a future OAuth start/callback bridge).

- **Dashboard-initiated cloud OAuth (implemented 2026-12-18)**: `oauth_start` command (admin only) → agent POST `act=add_backup_server&api=json` with `type=gdrive|dropbox|onedrive`, name, path, disk limit → follows the returned `redirect` with the fresh WHM session → extracts the provider consent URL from the meta-refresh page (host allowlist: accounts.google.com / dropbox.com / login.microsoftonline.com / login.live.com) → returns it as command output. Live check (gdrive, no consent given): consent URL host `accounts.google.com/o/oauth2/v2/auth`, `redirect_uri=https://s2.softaculous.com/gdrive/callback.php`, `scope=…/auth/drive.file`, state carries `loc_name`, `backup_loc`, `url`; dialog shows the link with a security warning, Cancel leaves destinations unchanged (`Local`, `GDRIVE GAANG`). Non-admin command readers get the `oauth_start` output masked (`hideOAuthOutputs`). **Not completed live**: provider consent + broker callback creating the destination (needs a cloud account to approve); Dropbox/OneDrive flows assumed same broker pattern, unprobed.

- **delete_destination false-failure bug (fixed 2026-12-18)**: for a real destination the panel POST `act=backup_servers&api=json` can delete the destination but return an empty/non-JSON body; the adapter previously required `done.msg` and reported "unexpected response" (failed) while the destination was actually gone (observed with id 1). `DeleteDestination` now re-reads `act=backup_servers` after the POST and reports success if the id is gone, failure if it is still present, and only falls back to the POST body when the list cannot be parsed.
- **Dropbox flow (1.3.8)**: manual auth code — authorize URL is `https://www.dropbox.com/oauth2/authorize?client_id=<appkey>&response_type=code&token_access_type=offline` (app key rendered in the add-server page; parsed by the agent), then `POST act=add_backup_server&api=json` with `dropbox_auth_code=<code>` returns `{"done":{"msg":...}}`. Invalid code → error `code doesn't exist or has expired`. Google Drive/OneDrive use the broker redirect (`auth_req=1` → provider consent URL → `s2.softaculous.com` callback → panel).

- **WHM one-time session purge (verified 2026-12-18)**: `Cpanel::Session->new()->purge($session, "gbackup-agent")` via `/usr/local/cpanel/3rdparty/bin/perl -I/usr/local/cpanel` deletes the session immediately; afterwards the cpsess URL returns 401 WHM login. The panel bridge now purges every session in `Close()` (and on login failure paths); `/usr/local/cpanel/logs/session_log` shows `PURGE root:<session> gbackup-agent`. Live `test_destination` on GDRIVE GAANG succeeded and logged the purge.
- **Panel bridge version guard**: bridge calls fail closed unless `backuply -v` matches the tested allowlist (default `1.3.8`, override `BACKUPLY_BRIDGE_VERSIONS`).
