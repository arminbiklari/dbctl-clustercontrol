package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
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
}

// ── Task definitions ────────────────────────────────────────────────────────────

func (r *pgClusterRepo) ListTaskDefinitions(ctx context.Context) ([]*ScheduledTaskDefinition, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT probe_key, display_name, description, task_type, enabled, interval_seconds, created_at, updated_at
		FROM scheduled_task_definitions
		ORDER BY task_type, probe_key`)
	if err != nil {
		return nil, fmt.Errorf("list task definitions: %w", err)
	}
	defer rows.Close()

	var out []*ScheduledTaskDefinition
	for rows.Next() {
		d := &ScheduledTaskDefinition{}
		if err := rows.Scan(&d.ProbeKey, &d.DisplayName, &d.Description, &d.TaskType,
			&d.Enabled, &d.IntervalSeconds, &d.CreatedAt, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (r *pgClusterRepo) GetTaskDefinition(ctx context.Context, key string) (*ScheduledTaskDefinition, error) {
	d := &ScheduledTaskDefinition{}
	err := r.pool.QueryRow(ctx, `
		SELECT probe_key, display_name, description, task_type, enabled, interval_seconds, created_at, updated_at
		FROM scheduled_task_definitions WHERE probe_key = $1`, key).
		Scan(&d.ProbeKey, &d.DisplayName, &d.Description, &d.TaskType,
			&d.Enabled, &d.IntervalSeconds, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get task definition %q: %w", key, err)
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

func scanReport(s rowScanner) (*Report, error) {
	rep := &Report{}
	if err := s.Scan(&rep.ID, &rep.ClusterName, &rep.ReportType,
		&rep.PeriodStart, &rep.PeriodEnd, &rep.GeneratedAt, &rep.Payload); err != nil {
		return nil, err
	}
	return rep, nil
}
