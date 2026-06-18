-- Binlog checkpoints: master GTID state snapshots taken every 60 seconds by the
-- binlog_checkpoint scheduler probe. Used to quantify data loss risk during
-- emergency failover — compare candidate's ExecutedGTIDSet against the latest
-- checkpoint to surface the GTID gap before promoting.
-- Rows older than 2 hours are pruned by the probe on each run.
CREATE TABLE IF NOT EXISTS binlog_checkpoints (
    id              BIGSERIAL    PRIMARY KEY,
    cluster_name    TEXT         NOT NULL,
    node_hostname   TEXT         NOT NULL,
    checkpoint_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
    gtid_executed   TEXT         NOT NULL DEFAULT '',
    binlog_file     TEXT         NOT NULL DEFAULT '',
    binlog_pos      BIGINT       NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_binlog_ckpt_cluster_time
    ON binlog_checkpoints (cluster_name, checkpoint_at DESC);
