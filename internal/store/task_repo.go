package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TaskRepo provides persistence for the scheduler's task definitions, the
// time-series tables written by the new probes, and the generated reports.
//
// These methods use direct pgx access on the embedded pool rather than the
// sqlc-generated layer, so new scheduler storage can evolve without the sqlc
// toolchain. pgClusterRepo satisfies this interface.
type TaskRepo interface {
	// Task definitions (DB-driven schedule + enabled flag).
	ListTaskDefinitions(ctx context.Context) ([]*ScheduledTaskDefinition, error)
	GetTaskDefinition(ctx context.Context, key string) (*ScheduledTaskDefinition, error)
	// SeedTaskDefinition inserts a definition only if absent (ON CONFLICT DO
	// NOTHING) so user edits to enabled/interval are never overwritten on restart.
	SeedTaskDefinition(ctx context.Context, def *ScheduledTaskDefinition) error
	UpdateTaskDefinition(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error

	// InnoDB samples.
	InsertInnoDBSample(ctx context.Context, s *InnoDBSample) error
	LatestInnoDBSamples(ctx context.Context, clusterName string) ([]*InnoDBSample, error)
	DeleteInnoDBSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Lock snapshots.
	InsertLockSnapshot(ctx context.Context, s *LockSnapshot) error
	LatestLockSnapshots(ctx context.Context, clusterName string) ([]*LockSnapshot, error)
	RecentLockSnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*LockSnapshot, error)
	DeleteLockSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Long-running query snapshots.
	InsertLongRunningQuerySnapshots(ctx context.Context, snaps []*LongRunningQuerySnapshot) error
	DeleteLongRunningQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Reports.
	InsertReport(ctx context.Context, r *Report) (int64, error)
	ListReports(ctx context.Context, clusterName string, limit int) ([]*Report, error)
	GetReport(ctx context.Context, id int64) (*Report, error)
	DeleteReportsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// ListScheduledRunsByKey returns the N most recent executions of a specific task.
	ListScheduledRunsByKey(ctx context.Context, probeKey string, limit int) ([]*ScheduledRun, error)

	// PMM samples collected by the pmm_collector probe.
	InsertPMMSample(ctx context.Context, s *PMMSample) error
	LatestPMMSamples(ctx context.Context, clusterName string) ([]*PMMSample, error)
	DeletePMMSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// Prunes for the flat (non-hypertable) tables that app-level cleanup owns.
	DeleteScheduledRunsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteJobsBefore(ctx context.Context, cutoff time.Time) (int64, error)

	// CountFailedScheduledRuns supports report aggregation (e.g. lag incidents).
	CountFailedScheduledRuns(ctx context.Context, probeKey string, since time.Time) (int, error)

	// Query analytics — delta-based QAN buckets (query_digest_metrics + query_user_metrics).
	InsertQueryDigestMetrics(ctx context.Context, rows []*QueryDigestMetric) error
	InsertQueryUserMetrics(ctx context.Context, rows []*QueryUserMetric) error
	SumQueryDigestMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryDigestSummary, error)
	SumQueryDBMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryDBSummary, error)
	SumQueryUserMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryUserSummary, error)
	QueryTimeseries(ctx context.Context, cluster, node, dimension, key string, since, until time.Time, bucketSec int) ([]*QueryTimeseriesPoint, error)
	DeleteQueryDigestMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteQueryUserMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error)
}

// ── Task definitions ────────────────────────────────────────────────────────────

func (r *pgClusterRepo) ListTaskDefinitions(ctx context.Context) ([]*ScheduledTaskDefinition, error) {
	rows, err := r.pool.Query(ctx, `
			SELECT probe_key, display_name, description, task_type, enabled, interval_seconds,
			       created_at, updated_at, trigger_requested_at
			FROM scheduled_task_definitions
			ORDER BY task_type, probe_key`)
	if err != nil {
		return nil, fmt.Errorf("list task definitions: %w", err)
	}
	defer rows.Close()

	var out []*ScheduledTaskDefinition
	for rows.Next() {
		d := &ScheduledTaskDefinition{}
		var trigger pgtype.Timestamptz
		if err := rows.Scan(&d.ProbeKey, &d.DisplayName, &d.Description, &d.TaskType,
			&d.Enabled, &d.IntervalSeconds, &d.CreatedAt, &d.UpdatedAt, &trigger); err != nil {
			return nil, err
		}
		if trigger.Valid {
			d.TriggerRequestedAt = &trigger.Time
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) GetTaskDefinition(ctx context.Context, key string) (*ScheduledTaskDefinition, error) {
	d := &ScheduledTaskDefinition{}
	var trigger pgtype.Timestamptz
	err := r.pool.QueryRow(ctx, `
				SELECT probe_key, display_name, description, task_type, enabled, interval_seconds,
				       created_at, updated_at, trigger_requested_at
			FROM scheduled_task_definitions WHERE probe_key = $1`, key).
		Scan(&d.ProbeKey, &d.DisplayName, &d.Description, &d.TaskType,
			&d.Enabled, &d.IntervalSeconds, &d.CreatedAt, &d.UpdatedAt, &trigger)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get task definition %q: %w", key, err)
	}
	if trigger.Valid {
		d.TriggerRequestedAt = &trigger.Time
	}
	return d, nil
}

func (r *pgClusterRepo) SeedTaskDefinition(ctx context.Context, def *ScheduledTaskDefinition) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO scheduled_task_definitions
			(probe_key, display_name, description, task_type, enabled, interval_seconds)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (probe_key) DO NOTHING`,
		def.ProbeKey, def.DisplayName, def.Description, def.TaskType, def.Enabled, def.IntervalSeconds)
	if err != nil {
		return fmt.Errorf("seed task definition %q: %w", def.ProbeKey, err)
	}
	return nil
}

func (r *pgClusterRepo) UpdateTaskDefinition(ctx context.Context, key string, enabled *bool, intervalSeconds *int) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE scheduled_task_definitions
		SET enabled          = COALESCE($2, enabled),
		    interval_seconds = COALESCE($3, interval_seconds),
		    updated_at       = NOW()
		WHERE probe_key = $1`,
		key, enabled, intervalSeconds)
	if err != nil {
		return fmt.Errorf("update task definition %q: %w", key, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ── InnoDB samples ──────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertInnoDBSample(ctx context.Context, s *InnoDBSample) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO innodb_samples
			(cluster_name, node_hostname, captured_at, buffer_pool_pages_total,
			 buffer_pool_pages_data, buffer_pool_pages_free, buffer_pool_hit_ratio,
			 rows_read, rows_inserted, rows_updated, rows_deleted, deadlocks)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		s.ClusterName, s.NodeHostname, s.CapturedAt, s.BufferPoolPagesTotal,
		s.BufferPoolPagesData, s.BufferPoolPagesFree, s.BufferPoolHitRatio,
		s.RowsRead, s.RowsInserted, s.RowsUpdated, s.RowsDeleted, s.Deadlocks)
	if err != nil {
		return fmt.Errorf("insert innodb sample: %w", err)
	}
	return nil
}

func (r *pgClusterRepo) LatestInnoDBSamples(ctx context.Context, clusterName string) ([]*InnoDBSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (node_hostname)
		       cluster_name, node_hostname, captured_at, buffer_pool_pages_total,
		       buffer_pool_pages_data, buffer_pool_pages_free, buffer_pool_hit_ratio,
		       rows_read, rows_inserted, rows_updated, rows_deleted, deadlocks
		FROM innodb_samples
		WHERE cluster_name = $1
		ORDER BY node_hostname, captured_at DESC`, clusterName)
	if err != nil {
		return nil, fmt.Errorf("latest innodb samples: %w", err)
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

func (r *pgClusterRepo) DeleteInnoDBSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "innodb_samples", "captured_at", cutoff)
}

// ── Lock snapshots ───────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertLockSnapshot(ctx context.Context, s *LockSnapshot) error {
	waits := s.LockWaits
	if waits == nil {
		waits = []LockWait{}
	}
	waitsJSON, err := json.Marshal(waits)
	if err != nil {
		return fmt.Errorf("marshal lock waits: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO lock_snapshots
			(cluster_name, node_hostname, captured_at, deadlocks_delta,
			 active_trx, blocked_trx, max_wait_age_sec, lock_waits)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		s.ClusterName, s.NodeHostname, s.CapturedAt, s.DeadlocksDelta,
		s.ActiveTrx, s.BlockedTrx, s.MaxWaitAgeSec, waitsJSON)
	if err != nil {
		return fmt.Errorf("insert lock snapshot: %w", err)
	}
	return nil
}

func (r *pgClusterRepo) LatestLockSnapshots(ctx context.Context, clusterName string) ([]*LockSnapshot, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (node_hostname)
		       cluster_name, node_hostname, captured_at, deadlocks_delta,
		       active_trx, blocked_trx, max_wait_age_sec, lock_waits
		FROM lock_snapshots
		WHERE cluster_name = $1
		ORDER BY node_hostname, captured_at DESC`, clusterName)
	if err != nil {
		return nil, fmt.Errorf("latest lock snapshots: %w", err)
	}
	defer rows.Close()
	return scanLockSnapshots(rows)
}

func (r *pgClusterRepo) RecentLockSnapshots(ctx context.Context, clusterName, nodeHostname string, since time.Time) ([]*LockSnapshot, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cluster_name, node_hostname, captured_at, deadlocks_delta,
		       active_trx, blocked_trx, max_wait_age_sec, lock_waits
		FROM lock_snapshots
		WHERE cluster_name = $1 AND node_hostname = $2 AND captured_at >= $3
		ORDER BY captured_at ASC`, clusterName, nodeHostname, since)
	if err != nil {
		return nil, fmt.Errorf("recent lock snapshots: %w", err)
	}
	defer rows.Close()
	return scanLockSnapshots(rows)
}

func (r *pgClusterRepo) DeleteLockSnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "lock_snapshots", "captured_at", cutoff)
}

func scanLockSnapshots(rows pgx.Rows) ([]*LockSnapshot, error) {
	var out []*LockSnapshot
	for rows.Next() {
		s := &LockSnapshot{}
		var waitsJSON []byte
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt, &s.DeadlocksDelta,
			&s.ActiveTrx, &s.BlockedTrx, &s.MaxWaitAgeSec, &waitsJSON); err != nil {
			return nil, err
		}
		if len(waitsJSON) > 0 {
			_ = json.Unmarshal(waitsJSON, &s.LockWaits)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ── Long-running query snapshots ──────────────────────────────────────────────────

func (r *pgClusterRepo) InsertLongRunningQuerySnapshots(ctx context.Context, snaps []*LongRunningQuerySnapshot) error {
	for _, s := range snaps {
		_, err := r.pool.Exec(ctx, `
			INSERT INTO long_running_query_snapshots
				(cluster_name, node_hostname, captured_at, process_id, db_user,
				 db_name, command, time_sec, state, info, rows_examined, rows_sent)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			s.ClusterName, s.NodeHostname, s.CapturedAt, s.ProcessID, s.DBUser,
			s.DBName, s.Command, s.TimeSec, s.State, s.Info, s.RowsExamined, s.RowsSent)
		if err != nil {
			return fmt.Errorf("insert long-running query snapshot: %w", err)
		}
	}
	return nil
}

func (r *pgClusterRepo) DeleteLongRunningQuerySnapshotsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "long_running_query_snapshots", "captured_at", cutoff)
}

// ── Reports ───────────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertReport(ctx context.Context, rep *Report) (int64, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `
		INSERT INTO reports (cluster_name, report_type, period_start, period_end, generated_at, payload)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id`,
		rep.ClusterName, rep.ReportType, rep.PeriodStart, rep.PeriodEnd, rep.GeneratedAt, rep.Payload).
		Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("insert report: %w", err)
	}
	return id, nil
}

func (r *pgClusterRepo) ListReports(ctx context.Context, clusterName string, limit int) ([]*Report, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, cluster_name, report_type, period_start, period_end, generated_at, payload
		FROM reports
		WHERE ($1 = '' OR cluster_name = $1)
		ORDER BY generated_at DESC
		LIMIT $2`, clusterName, limit)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	defer rows.Close()

	var out []*Report
	for rows.Next() {
		rep, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rep)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) GetReport(ctx context.Context, id int64) (*Report, error) {
	row := r.pool.QueryRow(ctx, `
		SELECT id, cluster_name, report_type, period_start, period_end, generated_at, payload
		FROM reports WHERE id = $1`, id)
	rep, err := scanReport(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get report %d: %w", id, err)
	}
	return rep, nil
}

func (r *pgClusterRepo) DeleteReportsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "reports", "generated_at", cutoff)
}

// ── Flat-table prunes owned by app-level cleanup ──────────────────────────────────

func (r *pgClusterRepo) DeleteScheduledRunsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "scheduled_job_runs", "started_at", cutoff)
}

func (r *pgClusterRepo) DeleteJobsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	// job_steps cascade-delete via the FK ON DELETE CASCADE.
	return r.execDeleteBefore(ctx, "jobs", "created_at", cutoff)
}

func (r *pgClusterRepo) ListScheduledRunsByKey(ctx context.Context, probeKey string, limit int) ([]*ScheduledRun, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, probe_key, started_at, finished_at, status,
		       clusters_seen, nodes_seen, rows_written, error_msg, log_output
		FROM scheduled_job_runs
		WHERE probe_key = $1
		ORDER BY started_at DESC
		LIMIT $2`, probeKey, limit)
	if err != nil {
		return nil, fmt.Errorf("list scheduled runs by key %q: %w", probeKey, err)
	}
	defer rows.Close()
	return scanScheduledRuns(rows)
}

// ── PMM samples ───────────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertPMMSample(ctx context.Context, s *PMMSample) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO pmm_samples
			(cluster_name, node_hostname, captured_at,
			 qps, threads_running, buffer_pool_hit_ratio, cpu_busy, mem_used, disk_io_util)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		s.ClusterName, s.NodeHostname, s.CapturedAt,
		s.QPS, s.ThreadsRunning, s.BufferPoolHitRatio, s.CPUBusy, s.MemUsed, s.DiskIOUtil)
	if err != nil {
		return fmt.Errorf("insert pmm sample: %w", err)
	}
	return nil
}

func (r *pgClusterRepo) LatestPMMSamples(ctx context.Context, clusterName string) ([]*PMMSample, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (node_hostname)
		       cluster_name, node_hostname, captured_at,
		       qps, threads_running, buffer_pool_hit_ratio, cpu_busy, mem_used, disk_io_util
		FROM pmm_samples
		WHERE cluster_name = $1
		ORDER BY node_hostname, captured_at DESC`, clusterName)
	if err != nil {
		return nil, fmt.Errorf("latest pmm samples: %w", err)
	}
	defer rows.Close()
	var out []*PMMSample
	for rows.Next() {
		s := &PMMSample{}
		if err := rows.Scan(&s.ClusterName, &s.NodeHostname, &s.CapturedAt,
			&s.QPS, &s.ThreadsRunning, &s.BufferPoolHitRatio, &s.CPUBusy, &s.MemUsed, &s.DiskIOUtil); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) DeletePMMSamplesBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "pmm_samples", "captured_at", cutoff)
}

func (r *pgClusterRepo) CountFailedScheduledRuns(ctx context.Context, probeKey string, since time.Time) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM scheduled_job_runs
		WHERE probe_key = $1 AND status = 'failed' AND started_at >= $2`, probeKey, since).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count failed scheduled runs: %w", err)
	}
	return n, nil
}

// ── helpers ───────────────────────────────────────────────────────────────────────

// execDeleteBefore runs a parameterised DELETE … WHERE <timeCol> < cutoff and
// returns the affected row count. table/timeCol are package-internal constants,
// never user input, so interpolating them is safe.
func (r *pgClusterRepo) execDeleteBefore(ctx context.Context, table, timeCol string, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx,
		fmt.Sprintf("DELETE FROM %s WHERE %s < $1", table, timeCol), cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete from %s: %w", table, err)
	}
	return tag.RowsAffected(), nil
}

// rowScanner abstracts pgx.Row and pgx.Rows for shared scan helpers.
type rowScanner interface {
	Scan(dest ...any) error
}

// ── Query analytics ───────────────────────────────────────────────────────────────

func (r *pgClusterRepo) InsertQueryDigestMetrics(ctx context.Context, rows []*QueryDigestMetric) error {
	if len(rows) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO query_digest_metrics
		  (cluster_name, node_hostname, collected_at, period_sec, digest, schema_name, query_sample,
		   query_count, query_time_ms, query_time_avg, query_time_max, lock_time_ms,
		   rows_sent, rows_examined, rows_affected, no_index_used)
		SELECT unnest($1::text[]),  unnest($2::text[]),  unnest($3::timestamptz[]),
		       unnest($4::int[]),   unnest($5::text[]),  unnest($6::text[]),  unnest($7::text[]),
		       unnest($8::bigint[]),unnest($9::float8[]),unnest($10::float8[]),unnest($11::float8[]),
		       unnest($12::float8[]),unnest($13::bigint[]),unnest($14::bigint[]),
		       unnest($15::bigint[]),unnest($16::bigint[])`,
		collectStrings(rows, func(r *QueryDigestMetric) string { return r.ClusterName }),
		collectStrings(rows, func(r *QueryDigestMetric) string { return r.NodeHostname }),
		collectTimes(rows, func(r *QueryDigestMetric) time.Time { return r.CollectedAt }),
		collectInts(rows, func(r *QueryDigestMetric) int { return r.PeriodSec }),
		collectStrings(rows, func(r *QueryDigestMetric) string { return r.Digest }),
		collectNullStrings(rows, func(r *QueryDigestMetric) *string { return r.SchemaName }),
		collectNullStrings(rows, func(r *QueryDigestMetric) *string { return r.QuerySample }),
		collectInt64s(rows, func(r *QueryDigestMetric) int64 { return r.QueryCount }),
		collectFloat64s(rows, func(r *QueryDigestMetric) float64 { return r.QueryTimeMs }),
		collectFloat64s(rows, func(r *QueryDigestMetric) float64 { return r.QueryTimeAvg }),
		collectFloat64s(rows, func(r *QueryDigestMetric) float64 { return r.QueryTimeMax }),
		collectFloat64s(rows, func(r *QueryDigestMetric) float64 { return r.LockTimeMs }),
		collectInt64s(rows, func(r *QueryDigestMetric) int64 { return r.RowsSent }),
		collectInt64s(rows, func(r *QueryDigestMetric) int64 { return r.RowsExamined }),
		collectInt64s(rows, func(r *QueryDigestMetric) int64 { return r.RowsAffected }),
		collectInt64s(rows, func(r *QueryDigestMetric) int64 { return r.NoIndexUsed }),
	)
	return err
}

func (r *pgClusterRepo) InsertQueryUserMetrics(ctx context.Context, rows []*QueryUserMetric) error {
	if len(rows) == 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO query_user_metrics
		  (cluster_name, node_hostname, collected_at, user_name,
		   query_count, query_time_ms, lock_time_ms,
		   rows_sent, rows_examined, rows_affected)
		SELECT unnest($1::text[]),  unnest($2::text[]),  unnest($3::timestamptz[]),
		       unnest($4::text[]),
		       unnest($5::bigint[]),unnest($6::float8[]),unnest($7::float8[]),
		       unnest($8::bigint[]),unnest($9::bigint[]),unnest($10::bigint[])`,
		collectStrings(rows, func(r *QueryUserMetric) string { return r.ClusterName }),
		collectStrings(rows, func(r *QueryUserMetric) string { return r.NodeHostname }),
		collectTimes(rows, func(r *QueryUserMetric) time.Time { return r.CollectedAt }),
		collectStrings(rows, func(r *QueryUserMetric) string { return r.UserName }),
		collectInt64s(rows, func(r *QueryUserMetric) int64 { return r.QueryCount }),
		collectFloat64s(rows, func(r *QueryUserMetric) float64 { return r.QueryTimeMs }),
		collectFloat64s(rows, func(r *QueryUserMetric) float64 { return r.LockTimeMs }),
		collectInt64s(rows, func(r *QueryUserMetric) int64 { return r.RowsSent }),
		collectInt64s(rows, func(r *QueryUserMetric) int64 { return r.RowsExamined }),
		collectInt64s(rows, func(r *QueryUserMetric) int64 { return r.RowsAffected }),
	)
	return err
}

func (r *pgClusterRepo) SumQueryDigestMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryDigestSummary, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
		  digest,
		  COALESCE(schema_name, '') AS schema_name,
		  COALESCE(MAX(query_sample), '') AS query_sample,
		  SUM(query_count)       AS query_count,
		  SUM(query_time_ms)     AS query_time_ms,
		  CASE WHEN SUM(query_count) > 0
		       THEN SUM(query_time_ms) / SUM(query_count)
		       ELSE 0 END        AS query_time_avg_ms,
		  MAX(query_time_max)    AS query_time_max_ms,
		  GREATEST(SUM(lock_time_ms), 0)  AS lock_time_ms,
		  GREATEST(SUM(rows_sent), 0)     AS rows_sent,
		  GREATEST(SUM(rows_examined), 0) AS rows_examined,
		  GREATEST(SUM(rows_affected), 0) AS rows_affected,
		  GREATEST(SUM(no_index_used), 0) AS no_index_used,
		  ROUND((SUM(query_time_ms) * 100.0 /
		    NULLIF(SUM(SUM(query_time_ms)) OVER (), 0))::numeric, 2)::float8 AS query_time_pct
		FROM query_digest_metrics
		WHERE cluster_name = $1 AND node_hostname = $2
		  AND collected_at >= $3 AND collected_at < $4
		GROUP BY digest, schema_name
		ORDER BY SUM(query_time_ms) DESC`,
		cluster, node, since, until)
	if err != nil {
		return nil, fmt.Errorf("sum query digest metrics: %w", err)
	}
	defer rows.Close()
	var out []*QueryDigestSummary
	for rows.Next() {
		s := &QueryDigestSummary{}
		if err := rows.Scan(&s.Digest, &s.SchemaName, &s.QuerySample,
			&s.QueryCount, &s.QueryTimeMs, &s.QueryTimeAvgMs, &s.QueryTimeMaxMs,
			&s.LockTimeMs, &s.RowsSent, &s.RowsExamined, &s.RowsAffected,
			&s.NoIndexUsed, &s.QueryTimePct); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) SumQueryDBMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryDBSummary, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
		  COALESCE(NULLIF(schema_name, ''), '(no schema)') AS schema_name,
		  SUM(query_count)   AS query_count,
		  SUM(query_time_ms) AS query_time_ms,
		  GREATEST(SUM(lock_time_ms), 0)  AS lock_time_ms,
		  GREATEST(SUM(rows_sent), 0)     AS rows_sent,
		  GREATEST(SUM(rows_examined), 0) AS rows_examined,
		  GREATEST(SUM(rows_affected), 0) AS rows_affected,
		  ROUND((SUM(query_time_ms) * 100.0 /
		    NULLIF(SUM(SUM(query_time_ms)) OVER (), 0))::numeric, 2)::float8 AS query_time_pct
		FROM query_digest_metrics
		WHERE cluster_name = $1 AND node_hostname = $2
		  AND collected_at >= $3 AND collected_at < $4
		GROUP BY schema_name
		ORDER BY SUM(query_time_ms) DESC`,
		cluster, node, since, until)
	if err != nil {
		return nil, fmt.Errorf("sum query db metrics: %w", err)
	}
	defer rows.Close()
	var out []*QueryDBSummary
	for rows.Next() {
		s := &QueryDBSummary{}
		if err := rows.Scan(&s.SchemaName, &s.QueryCount, &s.QueryTimeMs,
			&s.LockTimeMs, &s.RowsSent, &s.RowsExamined, &s.RowsAffected, &s.QueryTimePct); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) SumQueryUserMetrics(ctx context.Context, cluster, node string, since, until time.Time) ([]*QueryUserSummary, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT
		  user_name,
		  SUM(query_count)   AS query_count,
		  SUM(query_time_ms) AS query_time_ms,
		  GREATEST(SUM(lock_time_ms), 0)  AS lock_time_ms,
		  GREATEST(SUM(rows_sent), 0)     AS rows_sent,
		  GREATEST(SUM(rows_examined), 0) AS rows_examined,
		  GREATEST(SUM(rows_affected), 0) AS rows_affected,
		  ROUND((SUM(query_time_ms) * 100.0 /
		    NULLIF(SUM(SUM(query_time_ms)) OVER (), 0))::numeric, 2)::float8 AS query_time_pct
		FROM query_user_metrics
		WHERE cluster_name = $1 AND node_hostname = $2
		  AND collected_at >= $3 AND collected_at < $4
		GROUP BY user_name
		ORDER BY SUM(query_time_ms) DESC`,
		cluster, node, since, until)
	if err != nil {
		return nil, fmt.Errorf("sum query user metrics: %w", err)
	}
	defer rows.Close()
	var out []*QueryUserSummary
	for rows.Next() {
		s := &QueryUserSummary{}
		if err := rows.Scan(&s.UserName, &s.QueryCount, &s.QueryTimeMs,
			&s.LockTimeMs, &s.RowsSent, &s.RowsExamined, &s.RowsAffected, &s.QueryTimePct); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// QueryTimeseries returns the per-bucket load trend for one QAN dimension over
// [since, until) — the time-series the QAN tabs plot, as opposed to the single
// range-total the Sum* methods return. dimension selects source + filter column:
//
//	"query" → query_digest_metrics, filtered by digest
//	"db"    → query_digest_metrics, filtered by schema ('(no schema)' for NULL)
//	"user"  → query_user_metrics,   filtered by user_name
//
// An empty key yields the node-wide aggregate for that dimension's table.
// bucketSec is the bucket width; bucketing uses epoch-floor arithmetic so it works
// identically on plain PostgreSQL and TimescaleDB and supports arbitrary (sub-hour)
// widths. Within the retention window the source tables are small enough that this
// raw read needs no continuous-aggregate rollup. The filter column is a code
// constant (never user input); key is always parameterised.
func (r *pgClusterRepo) QueryTimeseries(ctx context.Context, cluster, node, dimension, key string, since, until time.Time, bucketSec int) ([]*QueryTimeseriesPoint, error) {
	if bucketSec <= 0 {
		bucketSec = 300
	}
	table, filterCol := "query_digest_metrics", "digest"
	switch dimension {
	case "db":
		filterCol = "COALESCE(NULLIF(schema_name, ''), '(no schema)')"
	case "user":
		table, filterCol = "query_user_metrics", "user_name"
	}

	args := []any{cluster, node, since, until, float64(bucketSec)}
	keyFilter := ""
	if key != "" {
		args = append(args, key)
		keyFilter = fmt.Sprintf(" AND %s = $6", filterCol)
	}

	q := fmt.Sprintf(`
		SELECT
		  to_timestamp(floor(extract(epoch FROM collected_at) / $5) * $5) AS bucket,
		  SUM(query_count)   AS query_count,
		  SUM(query_time_ms) AS query_time_ms,
		  CASE WHEN SUM(query_count) > 0
		       THEN SUM(query_time_ms) / SUM(query_count) ELSE 0 END AS query_time_avg_ms,
		  GREATEST(SUM(lock_time_ms), 0)  AS lock_time_ms,
		  GREATEST(SUM(rows_sent), 0)     AS rows_sent,
		  GREATEST(SUM(rows_examined), 0) AS rows_examined
		FROM %s
		WHERE cluster_name = $1 AND node_hostname = $2
		  AND collected_at >= $3 AND collected_at < $4%s
		GROUP BY 1
		ORDER BY 1`, table, keyFilter)

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query timeseries: %w", err)
	}
	defer rows.Close()
	var out []*QueryTimeseriesPoint
	for rows.Next() {
		p := &QueryTimeseriesPoint{}
		if err := rows.Scan(&p.Bucket, &p.QueryCount, &p.QueryTimeMs, &p.QueryTimeAvgMs,
			&p.LockTimeMs, &p.RowsSent, &p.RowsExamined); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) DeleteQueryDigestMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "query_digest_metrics", "collected_at", cutoff)
}

func (r *pgClusterRepo) DeleteQueryUserMetricsBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.execDeleteBefore(ctx, "query_user_metrics", "collected_at", cutoff)
}

// ── batch collect helpers (generic over the two metric row types) ──────────────────

func collectStrings[T any](s []T, f func(T) string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func collectNullStrings[T any](s []T, f func(T) *string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		if p := f(v); p != nil {
			out[i] = *p
		}
	}
	return out
}

func collectTimes[T any](s []T, f func(T) time.Time) []time.Time {
	out := make([]time.Time, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func collectInts[T any](s []T, f func(T) int) []int {
	out := make([]int, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func collectInt64s[T any](s []T, f func(T) int64) []int64 {
	out := make([]int64, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func collectFloat64s[T any](s []T, f func(T) float64) []float64 {
	out := make([]float64, len(s))
	for i, v := range s {
		out[i] = f(v)
	}
	return out
}

func scanReport(s rowScanner) (*Report, error) {
	rep := &Report{}
	if err := s.Scan(&rep.ID, &rep.ClusterName, &rep.ReportType,
		&rep.PeriodStart, &rep.PeriodEnd, &rep.GeneratedAt, &rep.Payload); err != nil {
		return nil, err
	}
	return rep, nil
}
