-- AI-assisted performance scores written by the SCHEDULER's ai_score probe (phase
-- 2 Smart Performance Advisor) and read by the HTTP SERVER for the statistics
-- page. One historical row per scoring run so trends can be charted; the latest
-- row per (cluster, node) is the current score.
CREATE TABLE IF NOT EXISTS ai_performance_scores (
    id            BIGSERIAL   PRIMARY KEY,
    cluster_name  TEXT        NOT NULL,
    node_hostname TEXT        NOT NULL,
    computed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    score         INTEGER     NOT NULL,
    rationale     TEXT,
    model         TEXT,
    tokens        INTEGER     NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_ai_scores_node_time
    ON ai_performance_scores (cluster_name, node_hostname, computed_at DESC);
