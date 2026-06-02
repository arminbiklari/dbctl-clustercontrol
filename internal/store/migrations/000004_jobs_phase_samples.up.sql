CREATE TABLE node_status_samples (
    cluster_name  VARCHAR(255) NOT NULL,
    node_hostname VARCHAR(255) NOT NULL,
    captured_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    reachable     BOOLEAN      NOT NULL DEFAULT FALSE,
    role          VARCHAR(20),
    is_master     BOOLEAN      NOT NULL DEFAULT FALSE,
    server_version TEXT,
    seconds_behind BIGINT,
    io_running    VARCHAR(20),
    sql_running   VARCHAR(20),
    gtid_executed TEXT,
    connect_error TEXT
);
CREATE INDEX idx_node_status_latest ON node_status_samples
    (cluster_name, node_hostname, captured_at DESC);

CREATE TABLE metrics_samples (
    cluster_name      VARCHAR(255)     NOT NULL,
    node_hostname     VARCHAR(255)     NOT NULL,
    captured_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    uptime            BIGINT,
    threads_connected BIGINT,
    threads_running   BIGINT,
    questions         BIGINT,
    slow_queries      BIGINT,
    qps               DOUBLE PRECISION
);
CREATE INDEX idx_metrics_latest ON metrics_samples
    (cluster_name, node_hostname, captured_at DESC);

CREATE TABLE scheduled_job_runs (
    id            BIGSERIAL   PRIMARY KEY,
    probe_key     VARCHAR(50) NOT NULL,
    started_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at   TIMESTAMPTZ,
    status        VARCHAR(20) NOT NULL DEFAULT 'running',
    clusters_seen INTEGER     NOT NULL DEFAULT 0,
    nodes_seen    INTEGER     NOT NULL DEFAULT 0,
    rows_written  BIGINT      NOT NULL DEFAULT 0,
    error_msg     TEXT
);
CREATE INDEX idx_sched_runs ON scheduled_job_runs(probe_key, started_at DESC);
