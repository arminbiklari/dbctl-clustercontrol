CREATE INDEX IF NOT EXISTS idx_reports_cluster_generated_at
    ON reports(cluster_name, generated_at DESC);

CREATE INDEX IF NOT EXISTS idx_anomaly_cluster_last_seen
    ON anomaly_events(cluster_name, last_seen_at DESC);

CREATE INDEX IF NOT EXISTS idx_anomaly_cluster_active_severity_time
    ON anomaly_events(cluster_name, severity, last_seen_at DESC)
    WHERE resolved_at IS NULL;
