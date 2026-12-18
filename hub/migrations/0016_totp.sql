-- Goal B: TOTP two-factor login for admins with one-time recovery codes.
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_secret text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_enabled boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS user_recovery_codes (
    user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash text NOT NULL,
    used_at  timestamptz,
    PRIMARY KEY (user_id, code_hash)
);
