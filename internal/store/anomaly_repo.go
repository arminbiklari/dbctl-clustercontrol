package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// AnomalyEvent is one anomaly detected by the statistical engine over a node's
// own time-series, optionally enriched with an LLM incident assessment. One row
// stays open (resolved_at NULL) per (cluster, node, metric, kind) while firing.
type AnomalyEvent struct {
	ID           int64      `json:"id"`
	ClusterName  string     `json:"cluster_name"`
	NodeHostname string     `json:"node_hostname"`
	Metric       string     `json:"metric"`
	Kind         string     `json:"kind"`     // spike | drop | trend | saturation | flap
	Severity     string     `json:"severity"` // critical | warning | info
	Score        float64    `json:"score"`
	Observed     *float64   `json:"observed,omitempty"`
	Baseline     *float64   `json:"baseline,omitempty"`
	Unit         string     `json:"unit,omitempty"`
	Description  string     `json:"description"`
	StartedAt    time.Time  `json:"started_at"`
	LastSeenAt   time.Time  `json:"last_seen_at"`
	ResolvedAt   *time.Time `json:"resolved_at,omitempty"`
	// LLM assessment of the node's active anomalies (shared across active events).
	Assessment      *string    `json:"assessment,omitempty"`
	AssessmentModel *string    `json:"assessment_model,omitempty"`
	AssessedAt      *time.Time `json:"assessed_at,omitempty"`
}

// Signature is the dedup key for an open anomaly (metric + kind).
func (e *AnomalyEvent) Signature() string { return e.Metric + "|" + e.Kind }

// UpsertAnomalyEvent inserts a new open anomaly or, when one already fires for the
// same (cluster, node, metric, kind), refreshes it: last_seen_at bumps, and score
// / severity / observed / baseline / description take the newer values. started_at
// is preserved so the UI can show how long the anomaly has persisted.
func (r *pgClusterRepo) UpsertAnomalyEvent(ctx context.Context, e *AnomalyEvent) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO anomaly_events
			(cluster_name, node_hostname, metric, kind, severity, score,
			 observed, baseline, unit, description, started_at, last_seen_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, now(), now())
		ON CONFLICT (cluster_name, node_hostname, metric, kind) WHERE resolved_at IS NULL
		DO UPDATE SET
			severity     = EXCLUDED.severity,
			score        = EXCLUDED.score,
			observed     = EXCLUDED.observed,
			baseline     = EXCLUDED.baseline,
			unit         = EXCLUDED.unit,
			description  = EXCLUDED.description,
			last_seen_at = now()`,
		e.ClusterName, e.NodeHostname, e.Metric, e.Kind, e.Severity, e.Score,
		e.Observed, e.Baseline, e.Unit, e.Description)
	if err != nil {
		return fmt.Errorf("upsert anomaly event: %w", err)
	}
	return nil
}

// ResolveAnomalyEventsExcept closes every open anomaly for a node whose signature
// ("metric|kind") is not in keep — i.e. anomalies that stopped firing this scan.
// Passing an empty keep set resolves all open anomalies for the node.
func (r *pgClusterRepo) ResolveAnomalyEventsExcept(ctx context.Context, clusterName, nodeHostname string, keep []string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE anomaly_events
		SET    resolved_at = now()
		WHERE  cluster_name = $1 AND node_hostname = $2 AND resolved_at IS NULL
		       AND (metric || '|' || kind) <> ALL($3)`,
		clusterName, nodeHostname, keep)
	if err != nil {
		return fmt.Errorf("resolve anomaly events: %w", err)
	}
	return nil
}

// ResolveClusterAnomalyEventsForMissingNodes closes open anomalies for nodes that
// are no longer present in the cluster config. This keeps removed hosts from
// looking active forever when the anomaly scan stops visiting them.
func (r *pgClusterRepo) ResolveClusterAnomalyEventsForMissingNodes(ctx context.Context, clusterName string, activeHostnames []string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE anomaly_events
		SET    resolved_at = now()
		WHERE  cluster_name = $1
		       AND resolved_at IS NULL
		       AND NOT (node_hostname = ANY($2))`,
		clusterName, activeHostnames)
	if err != nil {
		return 0, fmt.Errorf("resolve missing-node anomaly events: %w", err)
	}
	return tag.RowsAffected(), nil
}

// SetAnomalyAssessmentForNode records the LLM incident assessment on all of a
// node's currently-active anomalies (shared interpretation) and stamps assessed_at
// (used for the assessment cooldown).
func (r *pgClusterRepo) SetAnomalyAssessmentForNode(ctx context.Context, clusterName, nodeHostname, assessment, model string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE anomaly_events
		SET    assessment = $3, assessment_model = $4, assessed_at = $5
		WHERE  cluster_name = $1 AND node_hostname = $2 AND resolved_at IS NULL`,
		clusterName, nodeHostname, assessment, model, at)
	if err != nil {
		return fmt.Errorf("set anomaly assessment: %w", err)
	}
	return nil
}

// ListAnomalyEvents returns a node's anomalies. activeOnly limits to open events;
// otherwise it includes resolved events whose last_seen_at is within since.
func (r *pgClusterRepo) ListAnomalyEvents(ctx context.Context, clusterName, nodeHostname string, since time.Time, activeOnly bool) ([]*AnomalyEvent, error) {
	q := `
		SELECT id, cluster_name, node_hostname, metric, kind, severity, score,
		       observed, baseline, COALESCE(unit,''), description,
		       started_at, last_seen_at, resolved_at, assessment, assessment_model, assessed_at
		FROM   anomaly_events
		WHERE  cluster_name = $1 AND node_hostname = $2 AND last_seen_at >= $3`
	if activeOnly {
		q += ` AND resolved_at IS NULL`
	}
	q += ` ORDER BY (resolved_at IS NULL) DESC,
	               CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END,
	               last_seen_at DESC`

	rows, err := r.pool.Query(ctx, q, clusterName, nodeHostname, since)
	if err != nil {
		return nil, fmt.Errorf("list anomaly events: %w", err)
	}
	defer rows.Close()

	var out []*AnomalyEvent
	for rows.Next() {
		e := &AnomalyEvent{}
		if err := rows.Scan(&e.ID, &e.ClusterName, &e.NodeHostname, &e.Metric, &e.Kind,
			&e.Severity, &e.Score, &e.Observed, &e.Baseline, &e.Unit, &e.Description,
			&e.StartedAt, &e.LastSeenAt, &e.ResolvedAt, &e.Assessment, &e.AssessmentModel, &e.AssessedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListClusterAnomalyEvents returns recent anomaly events for every node in a
// cluster. It backs the cluster-level incident timeline.
func (r *pgClusterRepo) ListClusterAnomalyEvents(ctx context.Context, clusterName string, since time.Time, activeOnly bool, severity string, limit int) ([]*AnomalyEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `
		SELECT id, cluster_name, node_hostname, metric, kind, severity, score,
		       observed, baseline, COALESCE(unit,''), description,
		       started_at, last_seen_at, resolved_at, assessment, assessment_model, assessed_at
		FROM   anomaly_events
		WHERE  cluster_name = $1 AND last_seen_at >= $2
		       AND ($3 = '' OR severity = $3)`
	if activeOnly {
		q += ` AND resolved_at IS NULL`
	}
	q += ` ORDER BY (resolved_at IS NULL) DESC,
	               CASE severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END,
	               last_seen_at DESC
	        LIMIT $4`

	rows, err := r.pool.Query(ctx, q, clusterName, since, severity, limit)
	if err != nil {
		return nil, fmt.Errorf("list cluster anomaly events: %w", err)
	}
	defer rows.Close()

	var out []*AnomalyEvent
	for rows.Next() {
		e := &AnomalyEvent{}
		if err := rows.Scan(&e.ID, &e.ClusterName, &e.NodeHostname, &e.Metric, &e.Kind,
			&e.Severity, &e.Score, &e.Observed, &e.Baseline, &e.Unit, &e.Description,
			&e.StartedAt, &e.LastSeenAt, &e.ResolvedAt, &e.Assessment, &e.AssessmentModel, &e.AssessedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteAnomalyEventsBefore prunes resolved anomalies older than cutoff.
func (r *pgClusterRepo) DeleteAnomalyEventsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	if _, err := r.pool.Exec(ctx, `
		UPDATE anomaly_events
		SET    resolved_at = now()
		WHERE  resolved_at IS NULL AND last_seen_at < $1`, cutoff); err != nil {
		return 0, fmt.Errorf("resolve stale anomaly events: %w", err)
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM anomaly_events WHERE resolved_at IS NOT NULL AND resolved_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete anomaly events: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ── Time-series range readers (for the anomaly engine) ──────────────────────────

// ListMetricsSamplesRange returns a node's metrics_samples since `since`, oldest
// first, so the engine can compute baselines and detect deviations.
func (r *pgClusterRepo) ListMetricsSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*MetricsSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, uptime, threads_connected,
		       threads_running, questions, slow_queries, qps
		FROM   metrics_samples
		WHERE  cluster_name = $1 AND node_hostname = $2 AND captured_at >= $3
		ORDER  BY captured_at ASC`, clusterName, nodeHostname, since)
	if err != nil {
		return nil, fmt.Errorf("list metrics range: %w", err)
	}
	defer rows.Close()

	var out []*MetricsSample
	for rows.Next() {
		s := &MetricsSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Uptime,
			&s.ThreadsConnected, &s.ThreadsRunning, &s.Questions, &s.SlowQueries, &s.QPS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListClusterMetricsSamplesRange returns all metrics samples for a cluster since
// `since`, ordered for per-node aggregation without issuing one query per node.
func (r *pgClusterRepo) ListClusterMetricsSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*MetricsSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, uptime, threads_connected,
		       threads_running, questions, slow_queries, qps
		FROM   metrics_samples
		WHERE  cluster_name = $1 AND captured_at >= $2
		ORDER  BY node_hostname ASC, captured_at ASC`, clusterName, since)
	if err != nil {
		return nil, fmt.Errorf("list cluster metrics range: %w", err)
	}
	defer rows.Close()

	var out []*MetricsSample
	for rows.Next() {
		s := &MetricsSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Uptime,
			&s.ThreadsConnected, &s.ThreadsRunning, &s.Questions, &s.SlowQueries, &s.QPS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListNodeStatusSamplesRange returns a node's status samples since `since`, oldest
// first (used for replication-lag trend and reachability flap detection).
func (r *pgClusterRepo) ListNodeStatusSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*NodeStatusSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, reachable, role, is_master,
		       server_version, seconds_behind, io_running, sql_running, gtid_executed, connect_error
		FROM   node_status_samples
		WHERE  cluster_name = $1 AND node_hostname = $2 AND captured_at >= $3
		ORDER  BY captured_at ASC`, clusterName, nodeHostname, since)
	if err != nil {
		return nil, fmt.Errorf("list node status range: %w", err)
	}
	defer rows.Close()

	var out []*NodeStatusSample
	for rows.Next() {
		s := &NodeStatusSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Reachable,
			&s.Role, &s.IsMaster, &s.ServerVersion, &s.SecondsBehind, &s.IORunning,
			&s.SQLRunning, &s.GTIDExecuted, &s.ConnectError); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListClusterNodeStatusSamplesRange returns all node-status samples for a cluster
// since `since`, ordered for per-node aggregation.
func (r *pgClusterRepo) ListClusterNodeStatusSamplesRange(ctx context.Context, clusterName string, since time.Time) ([]*NodeStatusSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, reachable, role, is_master,
		       server_version, seconds_behind, io_running, sql_running, gtid_executed, connect_error
		FROM   node_status_samples
		WHERE  cluster_name = $1 AND captured_at >= $2
		ORDER  BY node_hostname ASC, captured_at ASC`, clusterName, since)
	if err != nil {
		return nil, fmt.Errorf("list cluster node status range: %w", err)
	}
	defer rows.Close()

	var out []*NodeStatusSample
	for rows.Next() {
		s := &NodeStatusSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Reachable,
			&s.Role, &s.IsMaster, &s.ServerVersion, &s.SecondsBehind, &s.IORunning,
			&s.SQLRunning, &s.GTIDExecuted, &s.ConnectError); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) ListClusterMetricsBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*MetricsSample, error) {
	if bucketSeconds <= 0 {
		bucketSeconds = 300
	}
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname,
		       to_timestamp(floor(extract(epoch from captured_at) / $3) * $3) AS bucket,
		       max(uptime)::bigint,
		       max(threads_connected)::bigint,
		       max(threads_running)::bigint,
		       max(questions)::bigint,
		       max(slow_queries)::bigint,
		       avg(qps)::double precision
		FROM metrics_samples
		WHERE cluster_name = $1 AND captured_at >= $2
		GROUP BY cluster_name, node_hostname, bucket
		ORDER BY node_hostname ASC, bucket ASC`, clusterName, since, bucketSeconds)
	if err != nil {
		return nil, fmt.Errorf("list cluster metrics buckets: %w", err)
	}
	defer rows.Close()

	var out []*MetricsSample
	for rows.Next() {
		s := &MetricsSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Uptime,
			&s.ThreadsConnected, &s.ThreadsRunning, &s.Questions, &s.SlowQueries, &s.QPS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) ListClusterNodeStatusBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*NodeStatusSample, error) {
	if bucketSeconds <= 0 {
		bucketSeconds = 300
	}
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname,
		       to_timestamp(floor(extract(epoch from captured_at) / $3) * $3) AS bucket,
		       bool_or(reachable),
		       max(role),
		       bool_or(is_master),
		       max(server_version),
		       max(seconds_behind)::bigint,
		       max(io_running),
		       max(sql_running),
		       max(gtid_executed),
		       max(connect_error)
		FROM node_status_samples
		WHERE cluster_name = $1 AND captured_at >= $2
		GROUP BY cluster_name, node_hostname, bucket
		ORDER BY node_hostname ASC, bucket ASC`, clusterName, since, bucketSeconds)
	if err != nil {
		return nil, fmt.Errorf("list cluster node status buckets: %w", err)
	}
	defer rows.Close()

	var out []*NodeStatusSample
	for rows.Next() {
		s := &NodeStatusSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.Reachable,
			&s.Role, &s.IsMaster, &s.ServerVersion, &s.SecondsBehind, &s.IORunning,
			&s.SQLRunning, &s.GTIDExecuted, &s.ConnectError); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListInnoDBSamplesRange returns a node's innodb_samples since `since`, oldest
// first (buffer-pool hit ratio + deadlock counters for the InnoDB detectors).
func (r *pgClusterRepo) ListInnoDBSamplesRange(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*InnoDBSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, buffer_pool_pages_total,
		       buffer_pool_pages_data, buffer_pool_pages_free, buffer_pool_hit_ratio,
		       rows_read, rows_inserted, rows_updated, rows_deleted, deadlocks
		FROM   innodb_samples
		WHERE  cluster_name = $1 AND node_hostname = $2 AND captured_at >= $3
		ORDER  BY captured_at ASC`, clusterName, nodeHostname, since)
	if err != nil {
		return nil, fmt.Errorf("list innodb range: %w", err)
	}
	defer rows.Close()

	var out []*InnoDBSample
	for rows.Next() {
		s := &InnoDBSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.BufferPoolPagesTotal,
			&s.BufferPoolPagesData, &s.BufferPoolPagesFree, &s.BufferPoolHitRatio,
			&s.RowsRead, &s.RowsInserted, &s.RowsUpdated, &s.RowsDeleted, &s.Deadlocks); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) ListClusterInnoDBBuckets(ctx context.Context, clusterName string, since time.Time, bucketSeconds int) ([]*InnoDBSample, error) {
	if bucketSeconds <= 0 {
		bucketSeconds = 300
	}
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname,
		       to_timestamp(floor(extract(epoch from captured_at) / $3) * $3) AS bucket,
		       max(buffer_pool_pages_total)::bigint,
		       max(buffer_pool_pages_data)::bigint,
		       max(buffer_pool_pages_free)::bigint,
		       avg(buffer_pool_hit_ratio)::double precision,
		       max(rows_read)::bigint,
		       max(rows_inserted)::bigint,
		       max(rows_updated)::bigint,
		       max(rows_deleted)::bigint,
		       max(deadlocks)::bigint
		FROM innodb_samples
		WHERE cluster_name = $1 AND captured_at >= $2
		GROUP BY cluster_name, node_hostname, bucket
		ORDER BY node_hostname ASC, bucket ASC`, clusterName, since, bucketSeconds)
	if err != nil {
		return nil, fmt.Errorf("list cluster innodb buckets: %w", err)
	}
	defer rows.Close()

	var out []*InnoDBSample
	for rows.Next() {
		s := &InnoDBSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.BufferPoolPagesTotal,
			&s.BufferPoolPagesData, &s.BufferPoolPagesFree, &s.BufferPoolHitRatio,
			&s.RowsRead, &s.RowsInserted, &s.RowsUpdated, &s.RowsDeleted, &s.Deadlocks); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// MetricsHourlyBucket is one row of the metrics_samples_hourly continuous
// aggregate (avg/max per hour) used for the seasonal baseline.
type MetricsHourlyBucket struct {
	Bucket              time.Time
	AvgQPS              *float64
	MaxQPS              *float64
	AvgThreadsRunning   *float64
	MaxThreadsConnected *float64
	MaxSlowQueries      *float64
}

// ListMetricsHourly reads the TimescaleDB continuous aggregate for a node since
// `since`. When the aggregate does not exist (TimescaleDB absent), it returns
// (nil, nil) so the caller falls back to raw samples instead of failing.
func (r *pgClusterRepo) ListMetricsHourly(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*MetricsHourlyBucket, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT bucket, avg_qps, max_qps, avg_threads_running, max_threads_connected, max_slow_queries
		FROM   metrics_samples_hourly
		WHERE  cluster_name = $1 AND node_hostname = $2 AND bucket >= $3
		ORDER  BY bucket ASC`, clusterName, nodeHostname, since)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" { // undefined_table
			return nil, nil
		}
		return nil, fmt.Errorf("list metrics hourly: %w", err)
	}
	defer rows.Close()

	var out []*MetricsHourlyBucket
	for rows.Next() {
		b := &MetricsHourlyBucket{}
		if err := rows.Scan(&b.Bucket, &b.AvgQPS, &b.MaxQPS, &b.AvgThreadsRunning,
			&b.MaxThreadsConnected, &b.MaxSlowQueries); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
