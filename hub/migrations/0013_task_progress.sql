-- Stuck Backuply task detection: progress history per running task.
CREATE TABLE IF NOT EXISTS task_progress (
    server_id      uuid NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    actid          text NOT NULL,
    progress       integer NOT NULL DEFAULT 0,
    action         text NOT NULL DEFAULT '',
    first_seen_at  timestamptz NOT NULL DEFAULT now(),
    last_change_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (server_id, actid)
);
