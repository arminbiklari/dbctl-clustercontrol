-- Cross-process task trigger: the HTTP SERVER sets trigger_requested_at; the
-- separate SCHEDULER process claims and clears it on its next loop iteration.
ALTER TABLE scheduled_task_definitions
    ADD COLUMN IF NOT EXISTS trigger_requested_at TIMESTAMPTZ;

-- Per-node advisor enrichment (PMM host metrics + PMM status), written by the
-- ANALYZER alongside recommendations and read by the HTTP SERVER. Stored as JSONB
-- so the wire shape can evolve without a schema change. One row per (cluster,node).
CREATE TABLE IF NOT EXISTS advisor_node_meta (
    cluster_name  TEXT        NOT NULL,
    node_hostname TEXT        NOT NULL,
    analyzed_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    host_metrics  JSONB,
    pmm_status    JSONB,
    PRIMARY KEY (cluster_name, node_hostname)
);
