-- Inventory observed on the server: accounts, destinations, restore points.
-- Stored as JSON arrays exactly as reported by the agent.
ALTER TABLE servers
    ADD COLUMN IF NOT EXISTS accounts       jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS destinations   jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS restore_points jsonb NOT NULL DEFAULT '[]'::jsonb;
