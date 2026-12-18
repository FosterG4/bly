-- Goal B: bootstrap agent tokens expire; agent certificate rotation.
ALTER TABLE servers ADD COLUMN IF NOT EXISTS enroll_token_expires_at timestamptz;
-- Legacy bundle tokens have no expiry; expire them so a fresh bundle is needed.
UPDATE servers SET enroll_token_expires_at = now() WHERE enroll_token_hash IS NOT NULL AND enroll_token_expires_at IS NULL;
