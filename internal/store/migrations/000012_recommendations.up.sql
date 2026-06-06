-- Recommendations written by the ANALYZER component; served by the HTTP SERVER.
-- Each analysis pass for a (cluster, node) replaces the previous set.
CREATE TABLE IF NOT EXISTS recommendations (
    id               BIGSERIAL PRIMARY KEY,
    cluster_name     TEXT        NOT NULL,
    node_hostname    TEXT        NOT NULL,
    analyzed_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    severity         TEXT        NOT NULL, -- critical | warning | info
    category         TEXT        NOT NULL,
    object           TEXT,
    message          TEXT        NOT NULL,
    suggested_action TEXT
);

CREATE INDEX IF NOT EXISTS recommendations_cluster_node_idx
    ON recommendations (cluster_name, node_hostname, analyzed_at DESC);
