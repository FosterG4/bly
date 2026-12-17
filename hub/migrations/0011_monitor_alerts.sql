-- Goal 2: per-server monitoring alert settings (thresholds, durations) and
-- mute-until. Empty settings = global defaults from the hub.
CREATE TABLE IF NOT EXISTS server_alert_settings (
    server_id   uuid PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    settings    jsonb NOT NULL DEFAULT '{}'::jsonb,
    muted_until timestamptz,
    updated_at  timestamptz NOT NULL DEFAULT now()
);
