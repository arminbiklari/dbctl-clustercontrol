-- Delta-based query metrics per probe cycle (one row per digest per collection period).
-- Each row represents the DELTA of perf_schema counters since the previous probe run,
-- so any time range can be queried with a simple SUM — no per-query delta math in the API.
CREATE TABLE query_digest_metrics (
    id            BIGSERIAL PRIMARY KEY,
    cluster_name  TEXT NOT NULL,
    node_hostname TEXT NOT NULL,
    collected_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    period_sec    INTEGER NOT NULL DEFAULT 300,
    digest        TEXT NOT NULL,
    schema_name   TEXT,
    query_sample  TEXT,
    query_count   BIGINT           NOT NULL DEFAULT 0,
    query_time_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    query_time_avg DOUBLE PRECISION NOT NULL DEFAULT 0,
    query_time_max DOUBLE PRECISION NOT NULL DEFAULT 0,
    lock_time_ms  DOUBLE PRECISION NOT NULL DEFAULT 0,
    rows_sent     BIGINT           NOT NULL DEFAULT 0,
    rows_examined BIGINT           NOT NULL DEFAULT 0,
    rows_affected BIGINT           NOT NULL DEFAULT 0,
    no_index_used BIGINT           NOT NULL DEFAULT 0
);
CREATE INDEX idx_qdm_cluster_time ON query_digest_metrics(cluster_name, node_hostname, collected_at DESC);
CREATE INDEX idx_qdm_digest       ON query_digest_metrics(cluster_name, node_hostname, digest);

-- User-level aggregate metrics per probe cycle (delta from previous run).
-- Sourced from performance_schema.events_statements_summary_by_user_by_event_name.
CREATE TABLE query_user_metrics (
    id            BIGSERIAL PRIMARY KEY,
    cluster_name  TEXT NOT NULL,
    node_hostname TEXT NOT NULL,
    collected_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    user_name     TEXT NOT NULL,
    query_count   BIGINT           NOT NULL DEFAULT 0,
    query_time_ms DOUBLE PRECISION NOT NULL DEFAULT 0,
    lock_time_ms  DOUBLE PRECISION NOT NULL DEFAULT 0,
    rows_sent     BIGINT           NOT NULL DEFAULT 0,
    rows_examined BIGINT           NOT NULL DEFAULT 0,
    rows_affected BIGINT           NOT NULL DEFAULT 0
);
CREATE INDEX idx_qum_cluster_time ON query_user_metrics(cluster_name, node_hostname, collected_at DESC);
