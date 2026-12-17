-- Current agent client certificate per server. Empty = certificate issued before
-- this migration (accepted until a new bundle is issued).
ALTER TABLE servers ADD COLUMN IF NOT EXISTS agent_cert_serial text NOT NULL DEFAULT '';

-- Remember that a rollout is canary-gated even if the canary server is deleted
-- (canary_server_id is then set to NULL and the rollout pauses).
ALTER TABLE assignments ADD COLUMN IF NOT EXISTS rollout_canary boolean NOT NULL DEFAULT false;
UPDATE assignments SET rollout_canary = true WHERE canary_server_id IS NOT NULL;
