CREATE INDEX IF NOT EXISTS idx_alert_rules_cluster_id
    ON alert_rules(cluster_name, id);

CREATE INDEX IF NOT EXISTS idx_alert_rules_cluster_enabled
    ON alert_rules(cluster_name, enabled, rule_type, metric_key);

CREATE INDEX IF NOT EXISTS idx_alert_notifications_event_sent
    ON alert_notifications(event_id, status)
    WHERE event_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_sqsnap_cluster_schema_time
    ON slow_query_snapshots(cluster_name, schema_name, snapshot_at DESC);

CREATE INDEX IF NOT EXISTS idx_tablestat_cluster_schema_time
    ON table_stat_snapshots(cluster_name, schema_name, captured_at DESC);
