-- The append-only trigger in 0001 covered UPDATE and DELETE. TRUNCATE bypasses
-- row-level triggers, so add a statement-level BEFORE TRUNCATE trigger.
-- Audit rows are only ever deleted with DROP TABLE (requires table owner/DDL).
DROP TRIGGER IF EXISTS audit_log_no_truncate ON audit_log;
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION audit_log_append_only();
