-- Bounded tails of Backuply log files from /var/backuply/logs (regular *.log
-- files only, allowlisted names, at most 10 files x 16 KiB / 200 lines).
ALTER TABLE servers
    ADD COLUMN IF NOT EXISTS logs jsonb NOT NULL DEFAULT '[]'::jsonb;
