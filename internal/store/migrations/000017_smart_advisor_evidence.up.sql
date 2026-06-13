-- Smart Advisor (phase 2) evidence enrichment.

-- Server configuration snapshot (key tuning variables + usage counters derived
-- from SHOW GLOBAL STATUS), written by the ANALYZER alongside host metrics and
-- read by the HTTP SERVER when assembling AI evidence. JSONB so the wire shape
-- can evolve without schema changes.
ALTER TABLE advisor_node_meta
    ADD COLUMN IF NOT EXISTS server_config JSONB;

-- Per-category sub-scores (performance/schema/security/config/capacity) for the
-- detailed AI performance score. JSON object of category -> 0-100 integer.
ALTER TABLE ai_performance_scores
    ADD COLUMN IF NOT EXISTS details JSONB;
