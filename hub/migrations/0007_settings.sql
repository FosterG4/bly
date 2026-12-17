-- Current Backuply settings read from the server (act=settings / act=email,
-- secrets removed by the adapter allowlist).
ALTER TABLE servers
    ADD COLUMN IF NOT EXISTS settings jsonb NOT NULL DEFAULT '{}'::jsonb;
