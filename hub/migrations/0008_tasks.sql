-- Backuply task list from `backuply --api act=tasks` (includes cron and panel
-- tasks, not only dashboard commands).
ALTER TABLE servers
    ADD COLUMN IF NOT EXISTS tasks jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS tasks_total integer NOT NULL DEFAULT 0;
