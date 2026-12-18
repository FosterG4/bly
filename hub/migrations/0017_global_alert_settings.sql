-- Goal D: global monitoring alert thresholds (edited from Settings); per-server
-- rows in server_alert_settings override these.
CREATE TABLE IF NOT EXISTS global_alert_settings (
    id         smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    settings   jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now()
);
