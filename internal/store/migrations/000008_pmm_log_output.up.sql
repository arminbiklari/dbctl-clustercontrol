-- Add execution log to scheduled task runs so the UI can show per-run output.
ALTER TABLE scheduled_job_runs ADD COLUMN log_output TEXT;

-- PMM metrics samples collected by the background pmm_collector probe.
CREATE TABLE IF NOT EXISTS pmm_samples (
    id                    BIGSERIAL    PRIMARY KEY,
    cluster_name          VARCHAR(255) NOT NULL,
    node_hostname         VARCHAR(255) NOT NULL,
    captured_at           TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    qps                   DOUBLE PRECISION,
    threads_running       DOUBLE PRECISION,
    buffer_pool_hit_ratio DOUBLE PRECISION,
    cpu_busy              DOUBLE PRECISION,
    mem_used              DOUBLE PRECISION,
    disk_io_util          DOUBLE PRECISION
);

CREATE INDEX IF NOT EXISTS pmm_samples_cluster_captured
    ON pmm_samples (cluster_name, captured_at DESC);
