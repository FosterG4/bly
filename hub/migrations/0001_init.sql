-- GBackup hub schema (PostgreSQL). Multi-tenant from day one.

CREATE TABLE IF NOT EXISTS clients (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text NOT NULL UNIQUE,
    notes       text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS groups (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    name        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (client_id, name)
);

CREATE TABLE IF NOT EXISTS servers (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id         uuid NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    group_id          uuid REFERENCES groups(id) ON DELETE SET NULL,
    name              text NOT NULL,
    hostname          text NOT NULL DEFAULT '',
    status            text NOT NULL DEFAULT 'pending', -- pending | active | disabled
    enroll_token_hash text,
    last_seen_at      timestamptz,
    agent_version     text NOT NULL DEFAULT '',
    adapter_version   text NOT NULL DEFAULT '',
    adapter_mode      text NOT NULL DEFAULT '',
    capabilities      text[] NOT NULL DEFAULT '{}',
    inventory         jsonb NOT NULL DEFAULT '{}'::jsonb,
    backuply_version  text NOT NULL DEFAULT '',
    panel             text NOT NULL DEFAULT '',
    panel_version     text NOT NULL DEFAULT '',
    os                text NOT NULL DEFAULT '',
    license_type      text NOT NULL DEFAULT '',
    license_status    text NOT NULL DEFAULT '',
    license_licensed_to text NOT NULL DEFAULT '',
    license_valid_till  text NOT NULL DEFAULT '',
    backup_data_path  text NOT NULL DEFAULT '',
    disk              jsonb NOT NULL DEFAULT '[]'::jsonb,
    jobs              jsonb NOT NULL DEFAULT '[]'::jsonb,
    backup_status_raw text NOT NULL DEFAULT '',
    task_db_raw       text NOT NULL DEFAULT '',
    restic            jsonb,
    errors            jsonb NOT NULL DEFAULT '[]'::jsonb,
    warnings          jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (client_id, name)
);
CREATE INDEX IF NOT EXISTS servers_last_seen_idx ON servers (last_seen_at);

CREATE TABLE IF NOT EXISTS templates (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    client_id   uuid REFERENCES clients(id) ON DELETE CASCADE, -- NULL = global template
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    spec        jsonb NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (client_id, name)
);

-- Assignment of a template to a group (with optional canary rollout) or to one server.
CREATE TABLE IF NOT EXISTS assignments (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    template_id      uuid NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
    group_id         uuid REFERENCES groups(id) ON DELETE CASCADE,
    server_id        uuid REFERENCES servers(id) ON DELETE CASCADE,
    canary_server_id uuid REFERENCES servers(id) ON DELETE SET NULL,
    promoted         boolean NOT NULL DEFAULT false,
    enabled          boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    CHECK ((group_id IS NOT NULL)::int + (server_id IS NOT NULL)::int = 1)
);
CREATE INDEX IF NOT EXISTS assignments_template_idx ON assignments (template_id);

-- Drift: desired jobs that don't match actual state (refreshed on ingest/mutation).
CREATE TABLE IF NOT EXISTS job_drift (
    id          bigserial PRIMARY KEY,
    server_id   uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    template_id uuid REFERENCES templates(id) ON DELETE CASCADE,
    job_name    text NOT NULL,
    kind        text NOT NULL, -- missing | disabled | spec_mismatch | extra | unsupported
    detail      jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (server_id, job_name)
);

-- Observed/triggered runs (backups parsed from --backup_status and command runs).
CREATE TABLE IF NOT EXISTS runs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id    uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    kind         text NOT NULL, -- backup | backup_now | restore | command | restic
    external_key text NOT NULL DEFAULT '',
    user_name    text NOT NULL DEFAULT '',
    job_name     text NOT NULL DEFAULT '',
    backup_type  text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT '',
    started_at   timestamptz,
    started_raw  text NOT NULL DEFAULT '',
    finished_at  timestamptz,
    size         text NOT NULL DEFAULT '',
    message      text NOT NULL DEFAULT '',
    details      jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS runs_server_started_idx ON runs (server_id, started_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS runs_external_key_idx ON runs (server_id, external_key) WHERE external_key <> '';

CREATE TABLE IF NOT EXISTS commands (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    server_id       uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    type            text NOT NULL,
    args            jsonb NOT NULL DEFAULT '{}'::jsonb,
    status          text NOT NULL DEFAULT 'pending', -- pending | dispatched | succeeded | failed | rejected | cancelled
    confirmed       boolean NOT NULL DEFAULT false,
    signature       text NOT NULL DEFAULT '',
    key_id          text NOT NULL DEFAULT '',
    issued_at       timestamptz,
    dispatched_at   timestamptz,
    finished_at     timestamptz,
    exit_code       integer,
    output          text NOT NULL DEFAULT '',
    error           text NOT NULL DEFAULT '',
    requested_by    text NOT NULL DEFAULT 'admin',
    created_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS commands_server_status_idx ON commands (server_id, status);
CREATE INDEX IF NOT EXISTS commands_pending_idx ON commands (status) WHERE status IN ('pending','dispatched');

-- Append-only audit log.
CREATE TABLE IF NOT EXISTS audit_log (
    id          bigserial PRIMARY KEY,
    at          timestamptz NOT NULL DEFAULT now(),
    actor       text NOT NULL,
    action      text NOT NULL,
    entity_type text NOT NULL DEFAULT '',
    entity_id   text NOT NULL DEFAULT '',
    detail      jsonb NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS audit_log_at_idx ON audit_log (at DESC);

CREATE OR REPLACE FUNCTION audit_log_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS audit_log_no_update ON audit_log;
CREATE TRIGGER audit_log_no_update BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_append_only();

-- Hub-owned key material. In production these should live in a secret vault.
CREATE TABLE IF NOT EXISTS hub_keys (
    name        text PRIMARY KEY,
    value       text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
