-- One-command onboarding: panel hint, tags/notes, installer progress and
-- one-time install tokens (exchanged for a client certificate on enroll).
ALTER TABLE servers
    ADD COLUMN IF NOT EXISTS tags            jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS notes           text  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS panel_hint      text  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS install_status  text  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS install_message text  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS install_step_at timestamptz;

CREATE TABLE IF NOT EXISTS install_tokens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id  uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX IF NOT EXISTS install_tokens_server_idx ON install_tokens (server_id);
