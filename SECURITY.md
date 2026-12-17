# SECURITY.md: Security Instructions for AI Agents

Read this with `AGENTS.md` before changing the hub, agent, dashboard, installer or protocol.

GBackup agents run as **root**. A mistake here can give an attacker every managed server.

## 1. Stop and ask the operator

- A feature needs a weaker rule than the ones here or in `AGENTS.md`.
- You need a free shell command, arbitrary file access or a new open port.
- You change authentication, signing, certificates, encryption or enrollment.
- You find a secret in the repository or logs, or an existing security hole. Report it and do not copy the secret.

## 2. Always

- Check session and role on the **server side** for every request. Hiding a button is not protection.
- Treat everything from an agent or server (logs, names, filenames, output) as untrusted. Validate it, and escape it in the UI.
- Validate every command argument in the hub **and** again in the agent. Reject `..`, unexpected symlinks and values that start with `-`.
- Run programs with argv, never a shell string.
- Use parameterized SQL.
- Keep secrets write-only, encrypted at rest and redacted from logs, errors, API responses and command output.
- Write an audit entry for every action that changes something: who, what, which server, result.

## 3. Never

- Disable TLS or signature verification, even to make a test pass.
- Put secrets in code, URLs, logs, test fixtures, commits or your replies.
- Write to Backuply's SQLite files.
- Allow any origin in CORS or cross-origin checks.
- Add a debug endpoint, default password or authentication bypass.

## 4. Controls to keep or build

**In the existing build** (verify in code before relying on them): bcrypt passwords (12+ characters), `__Host-` HttpOnly Secure cookie, login rate limit, roles (admin, operator, viewer), cross-origin write protection, mTLS agent certificates, ed25519 signed commands, command whitelist and expiry, confirm step for destructive commands, hub keys encrypted with AES-256-GCM under `GBACKUP_KEK`, audit log.

**Required** (check, then build if missing):

1. Two-factor login for admins.
2. Session idle timeout; revoke sessions on password or role change.
3. Destination credentials encrypted and redacted everywhere.
4. Agent rejects expired or already executed command IDs.
5. Install token: one use, expires in 1 hour.
6. Installer verifies the hub identity and the agent binary checksum or signature.
7. Agent updates are signed and can be rolled back.
8. Download links require login, expire and give access to one backup only.

## 5. Required tests

For each new endpoint or command, test that these are rejected:

- missing session or wrong role
- bad origin
- invalid signature, expired or repeated command
- reused or expired install token
- unsafe argument or path
- one agent reading or changing another server's data

Also test that secrets do not appear in responses or logs. Run `govulncheck ./...` and `pnpm audit` when dependencies change.

## 6. In your task summary

State any security impact, which checks you ran, and what you did not verify.
