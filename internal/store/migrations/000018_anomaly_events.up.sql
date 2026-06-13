-- Incident Radar: anomalies detected by the statistical engine over dbctl's own
-- time-series, optionally enriched with an LLM incident assessment.
CREATE TABLE IF NOT EXISTS anomaly_events (
    id               BIGSERIAL    PRIMARY KEY,
    cluster_name     VARCHAR(255) NOT NULL,
    node_hostname    VARCHAR(255) NOT NULL,
    metric           VARCHAR(64)  NOT NULL,            -- qps, threads_connected, seconds_behind, …
    kind             VARCHAR(16)  NOT NULL,            -- spike | drop | trend | saturation | flap
    severity         VARCHAR(16)  NOT NULL,            -- critical | warning | info
    score            DOUBLE PRECISION NOT NULL,        -- deviation magnitude (z / MAD score)
    observed         DOUBLE PRECISION,                 -- latest value
    baseline         DOUBLE PRECISION,                 -- learned baseline (mean/median)
    unit             VARCHAR(24),
    description      TEXT         NOT NULL,
    started_at       TIMESTAMPTZ  NOT NULL DEFAULT now(),
    last_seen_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    resolved_at      TIMESTAMPTZ,                      -- NULL while the anomaly is active
    -- LLM incident assessment (nullable; populated by the anomaly_scan probe when
    -- ai.enabled and a new warning/critical anomaly fires).
    assessment       TEXT,
    assessment_model VARCHAR(128),
    assessed_at      TIMESTAMPTZ
);

-- One open event per (node, metric, kind): the scan upserts into it, escalating
-- score/severity and bumping last_seen_at, and closes it via resolved_at.
CREATE UNIQUE INDEX IF NOT EXISTS uq_anomaly_open
    ON anomaly_events (cluster_name, node_hostname, metric, kind)
    WHERE resolved_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_anomaly_node_time
    ON anomaly_events (cluster_name, node_hostname, last_seen_at DESC);
