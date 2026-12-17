# Ansible provisioning (skeleton)

Provision Backuply Server and a GBackup agent on a fleet of cPanel/WHM hosts.

## Steps performed by `provision-backuply.yml`

1. Install Backuply Server using the official root installer, verified against
   the `backuply_installer_checksum` SHA-256 value.
2. Ensure outbound firewall access to `*.softaculous.com` (documented mirrors).
3. Create a Backuply API key restricted to `127.0.0.1` (manual step — keys are
   created in the Backuply UI: Home → API Keys → Add New, IP `127.0.0.1`).
4. Install the `gbackup-agent` static binary and the systemd unit.
5. Write the hub-issued bundle to `/etc/gbackup/agent.json` (mode `0600`) and
   start the service.
6. Optionally call the Settings API (`act=settings`) **from the server itself**
   — disabled by default (`backuply_settings_api_enabled: false`); see the caveat
   below before enabling it.

## Usage

```bash
ansible-playbook -i inventory.ini provision-backuply.yml \
  -e gbackup_agent_bundle=/path/to/agent-<server-id>.json \
  -e backuply_soft_email=admin@example.com \
  -e backuply_data_path=/home/backuplyData
```

The bundle is generated per server in the dashboard (**Servers → server → Issue
agent bundle**; `POST /api/v1/servers/{id}/bundle`). Deliver it out-of-band (Ansible Vault / `copy` with
`mode: '0600'`); do not commit it.

## Installer checksum

The playbook downloads the Backuply root installer from
`https://a.softaculous.com/backuply-server/files/install.sh` and verifies it
with `backuply_installer_checksum` (default
`sha256:2d8ebdaefb0f67bac052710436e5496269f4ae486a2aa14836d9a47e880b03a8`,
the installer downloaded 2026-12-16, 1838 bytes). The script may change
upstream, so re-verify and update the checksum out-of-band before running.
Recompute it with:

```bash
curl -fsSL https://a.softaculous.com/backuply-server/files/install.sh | sha256sum
```

Override it per run with `-e backuply_installer_checksum=sha256:<hash>`.

## Notes

- The optional Settings API task (`when: backuply_settings_api_enabled | bool`)
  is off by default and is **not required for GBackup operation** — the agent
  manages jobs through `backuply --api` CLI. On cPanel/WHM the plugin path is
  `/cgi/backuply/index.php` (not `/backuply/index.php`), and a Backuply API key
  alone cannot authenticate to that URL: whm/cpsrvd requires a WHM session
  cookie obtained via WHM API `create_user_session` (or Basic auth with root).
- Verify the WHM/cPanel port used by the Backuply Admin API on the target
  (the public Settings API example does not state a port). The default the
  agent assumes is `https://127.0.0.1:2087/backuply/index.php`; override with
  `BACKUPLY_API_URL` in `/etc/gbackup/agent.env`.
- Job changes use `backuply --api` (discovered on Backuply 1.3.8).
- The official Settings API example disables TLS verification. This agent never
  does: point `BACKUPLY_API_CA` at the panel CA that issued the WHM certificate.
