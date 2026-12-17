# GBackup: Service and Failure Monitoring (Product Spec for AI Agents)

Companion to `BACKUPLY_MASTER_SPEC.md` and `SERVER_MONITORING_SPEC.md`. Same agent, same dashboard, same alert channels. For service checks, this file replaces the "Service stopped" row and the Services row in the monitoring spec.

## 1. Goal

When something breaks or a service dies, I know within 1 minute: which server, what broke, since when, the likely reason, and what I can do.

## 2. What to check

| Area | Checks |
|---|---|
| Server | agent heartbeat lost, unexpected reboot, out-of-memory kill, filesystem read-only, disk I/O errors |
| Web | Apache, LiteSpeed or Nginx; PHP-FPM |
| Database | MySQL or MariaDB, PostgreSQL if installed (process up and answers a test connection) |
| Mail, DNS, FTP, SSH | the services actually installed on that server |
| Control panel | cPanel, DirectAdmin or Webuzo services |
| Backuply | cron entry present, task database healthy, license valid, destinations reachable, stuck tasks, errors in logs |
| Ports and sites | chosen TCP ports, HTTP status and SSL expiry for chosen URLs, checked from the hub |

- The agent **detects installed services** and suggests what to watch. I can add or remove any.
- A service is healthy only if it is running **and** responds, where a safe test exists.
- A task is "stuck" if its progress does not change for 30 minutes (configurable).
- If the agent is offline, show server status **unknown** for services. Also ping the server from the hub to tell "server down" from "agent down", and say so if ping is blocked.

## 3. States and incidents

- States: OK, Warning, Down, Unknown.
- Check every 30 seconds. Open an incident after 2 failed checks, close it after 2 good checks.
- One incident per problem: start, end, duration, last 50 related log lines, actions taken, notes.
- If a whole server is down, send one alert, not one per service.
- A service that restarts 3 times in 10 minutes is "flapping" and raises its own alert.
- Maintenance mode mutes alerts for a chosen time.

## 4. Dashboard

- **Home:** open incidents first, worst at the top.
- **Server page, "Services" tab:** state, uptime, restart count, last error, log viewer.
- **Incidents page:** history, filters, acknowledge.

## 5. Notifications

Send on open and on resolve by Telegram, email or webhook. Repeat critical incidents every 30 minutes until acknowledged. Include server, service, time, reason and a dashboard link.

## 6. Restart actions

- **Restart** button per service, admin only, with confirmation and audit log.
- **Auto-restart** is **off by default**, enabled per service, at most 3 tries in 10 minutes, then stop and alert.
- Only services on an allowlist. No free shell commands.
- These are the only monitoring features that change the server. Everything else is read-only.

## 7. Limits

The hub cannot alert if the hub itself is down. Provide a health URL and document how to watch it with an external uptime checker.
