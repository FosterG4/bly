-- Goal 3 service health: watch list, per-service state machine counters and
-- incidents (one open incident per server/kind/service).
CREATE TABLE IF NOT EXISTS service_watch (
    server_id    uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    service      text NOT NULL,
    auto_restart boolean NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (server_id, service)
);

CREATE TABLE IF NOT EXISTS service_watch_init (
    server_id      uuid PRIMARY KEY REFERENCES servers(id) ON DELETE CASCADE,
    initialized_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS service_state (
    server_id        uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    service          text NOT NULL,
    state            text NOT NULL DEFAULT 'unknown',
    consecutive_fail integer NOT NULL DEFAULT 0,
    consecutive_ok   integer NOT NULL DEFAULT 0,
    restarts         integer NOT NULL DEFAULT 0,
    last_status      text NOT NULL DEFAULT '',
    last_checked_at  timestamptz,
    restarts_window  timestamptz[] NOT NULL DEFAULT '{}',
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (server_id, service)
);

CREATE TABLE IF NOT EXISTS incidents (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id       uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    kind            text NOT NULL,
    service         text NOT NULL DEFAULT '',
    severity        text NOT NULL DEFAULT 'error',
    state           text NOT NULL DEFAULT 'open',
    reason          text NOT NULL DEFAULT '',
    started_at      timestamptz NOT NULL DEFAULT now(),
    ended_at        timestamptz,
    acknowledged_at timestamptz,
    acknowledged_by text,
    notes           text NOT NULL DEFAULT '',
    actions         jsonb NOT NULL DEFAULT '[]'::jsonb,
    log_tail        text NOT NULL DEFAULT '',
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS incidents_open_uniq ON incidents(server_id, kind, service) WHERE ended_at IS NULL;
CREATE INDEX IF NOT EXISTS incidents_server_idx ON incidents(server_id, started_at DESC);
CREATE INDEX IF NOT EXISTS incidents_open_idx ON incidents(started_at DESC) WHERE ended_at IS NULL;
