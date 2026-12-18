-- Goal B: destructive commands expire a few minutes after confirmation.
-- confirmed_at records when the admin confirmed (or when a non-destructive
-- command was created already confirmed).
ALTER TABLE commands ADD COLUMN IF NOT EXISTS confirmed_at timestamptz;
UPDATE commands SET confirmed_at = COALESCE(confirmed_at, created_at) WHERE confirmed = true;
