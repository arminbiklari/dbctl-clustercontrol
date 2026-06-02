-- Scheduler task definitions: stores per-task configuration (enabled flag and
-- interval override). Seeded automatically on daemon start for every registered
-- probe; UI changes are persisted here and re-applied after restarts.
CREATE TABLE scheduled_task_definitions (
    probe_key        VARCHAR(50)  PRIMARY KEY,
    display_name     VARCHAR(255) NOT NULL DEFAULT '',
    description      TEXT         NOT NULL DEFAULT '',
    task_type        VARCHAR(50)  NOT NULL DEFAULT 'collection',
    enabled          BOOLEAN      NOT NULL DEFAULT TRUE,
    interval_seconds INTEGER      NOT NULL DEFAULT 300,
    created_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- InnoDB buffer-pool and row-operation samples, written by the innodb_health probe.
CREATE TABLE innodb_samples (
    cluster_name            VARCHAR(255)     NOT NULL,
    node_hostname           VARCHAR(255)     NOT NULL,
    captured_at             TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    buffer_pool_pages_total BIGINT,
    buffer_pool_pages_data  BIGINT,
    buffer_pool_pages_free  BIGINT,
    buffer_pool_hit_ratio   DOUBLE PRECISION,
    rows_read               BIGINT,
    rows_inserted           BIGINT,
    rows_updated            BIGINT,
    rows_deleted            BIGINT,
    deadlocks               BIGINT
);
CREATE INDEX idx_innodb_latest ON innodb_samples(cluster_name, node_hostname, captured_at DESC);

-- Long-running query captures: processlist rows exceeding a duration threshold,
-- written by the long_running_queries probe for after-the-fact diagnosis.
CREATE TABLE long_running_query_snapshots (
    cluster_name  VARCHAR(255) NOT NULL,
    node_hostname VARCHAR(255) NOT NULL,
    captured_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    process_id    BIGINT       NOT NULL,
    db_user       VARCHAR(255),
    db_name       VARCHAR(255),
    command       VARCHAR(64),
    time_sec      BIGINT,
    state         TEXT,
    info          TEXT,
    rows_examined BIGINT,
    rows_sent     BIGINT
);
CREATE INDEX idx_long_query_latest ON long_running_query_snapshots(cluster_name, node_hostname, captured_at DESC);

-- Generated reports (monthly / manual). Payload holds the aggregated sections
-- as JSON so report shape can evolve without schema changes.
CREATE TABLE reports (
    id           BIGSERIAL    PRIMARY KEY,
    cluster_name VARCHAR(255) NOT NULL DEFAULT '',
    report_type  VARCHAR(50)  NOT NULL,
    period_start TIMESTAMPTZ,
    period_end   TIMESTAMPTZ,
    generated_at TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    payload      JSONB        NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX idx_reports_recent ON reports(report_type, generated_at DESC);
