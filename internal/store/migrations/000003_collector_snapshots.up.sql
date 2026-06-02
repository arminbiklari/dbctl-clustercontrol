CREATE TABLE slow_query_snapshots (
    id                    BIGSERIAL        PRIMARY KEY,
    cluster_name          VARCHAR(255)     NOT NULL,
    node_hostname         VARCHAR(255)     NOT NULL,
    snapshot_at           TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    digest                VARCHAR(64)      NOT NULL,
    schema_name           VARCHAR(255),
    query_sample          TEXT,
    exec_count            BIGINT,
    total_latency_ms      DOUBLE PRECISION,
    avg_latency_ms        DOUBLE PRECISION,
    max_latency_ms        DOUBLE PRECISION,
    avg_rows_examined     DOUBLE PRECISION,
    avg_rows_sent         DOUBLE PRECISION,
    sum_no_index_used     BIGINT,
    sum_no_good_index_used BIGINT
);
CREATE INDEX idx_sqsnap_cluster ON slow_query_snapshots(cluster_name, node_hostname, snapshot_at DESC);

CREATE TABLE table_stat_snapshots (
    id             BIGSERIAL    PRIMARY KEY,
    cluster_name   VARCHAR(255) NOT NULL,
    node_hostname  VARCHAR(255) NOT NULL,
    schema_name    VARCHAR(255) NOT NULL,
    table_name     VARCHAR(255) NOT NULL,
    captured_at    TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    engine         VARCHAR(64),
    row_count      BIGINT,
    avg_row_length BIGINT,
    data_length    BIGINT,
    index_length   BIGINT,
    data_free      BIGINT,
    auto_increment BIGINT
);
CREATE INDEX idx_tablestat ON table_stat_snapshots
    (cluster_name, node_hostname, schema_name, table_name, captured_at DESC);

CREATE TABLE index_usage_snapshots (
    id            BIGSERIAL    PRIMARY KEY,
    cluster_name  VARCHAR(255) NOT NULL,
    node_hostname VARCHAR(255) NOT NULL,
    schema_name   VARCHAR(255) NOT NULL,
    table_name    VARCHAR(255) NOT NULL,
    index_name    VARCHAR(255) NOT NULL,
    captured_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    rows_read     BIGINT,
    rows_inserted BIGINT,
    rows_updated  BIGINT,
    rows_deleted  BIGINT
);
CREATE INDEX idx_idxusage ON index_usage_snapshots
    (cluster_name, node_hostname, schema_name, table_name, index_name, captured_at DESC);
