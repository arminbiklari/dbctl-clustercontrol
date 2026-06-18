CREATE TABLE IF NOT EXISTS lock_snapshots (
    cluster_name     VARCHAR(255) NOT NULL,
    node_hostname    VARCHAR(255) NOT NULL,
    captured_at      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    deadlocks_delta  BIGINT,
    active_trx       INT,
    blocked_trx      INT,
    max_wait_age_sec INT,
    lock_waits       JSONB
);

CREATE INDEX IF NOT EXISTS idx_lock_snapshots_latest
    ON lock_snapshots (cluster_name, node_hostname, captured_at DESC);
