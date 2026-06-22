package store

import (
	"context"
	"fmt"
)

// timeseriesTables maps each time-series table to its time column. When the
// timescaledb extension is available these are promoted to hypertables with
// compression and retention policies; otherwise they remain ordinary tables and
// the daemon still works (just without automatic partitioning/compression).
var timeseriesTables = []struct{ table, timeCol string }{
	{"node_status_samples", "captured_at"},
	{"metrics_samples", "captured_at"},
	{"slow_query_snapshots", "snapshot_at"},
	{"table_stat_snapshots", "captured_at"},
	{"index_usage_snapshots", "captured_at"},
	{"innodb_samples", "captured_at"},
	{"long_running_query_snapshots", "captured_at"},
	{"lock_snapshots", "captured_at"},
	// QAN delta tables: highest row volume of the lot. Promoted to hypertables so
	// retention drops chunks (no DELETE bloat) and cold chunks compress. Their bare
	// id primary key is removed in migration 000020 so create_hypertable accepts them.
	{"query_digest_metrics", "collected_at"},
	{"query_user_metrics", "collected_at"},
}

// TimescaleResult summarizes what MigrateTimescale did, for logging by the caller.
type TimescaleResult struct {
	Enabled  bool     // true when the timescaledb extension is installed and DDL ran
	Warnings []string // non-fatal issues (policy already exists, compression unsupported, …)
}

// MigrateTimescale promotes the time-series tables to TimescaleDB hypertables and
// installs compression, retention, and continuous-aggregate policies. It is a
// no-op (Enabled=false) when the timescaledb extension is not available on the
// server, so plain-PostgreSQL deployments keep working on flat tables.
//
// Statements are executed one at a time (never bundled into a single implicit
// transaction) because continuous-aggregate and hypertable DDL cannot run inside
// a transaction block. Per-statement errors are collected as warnings rather than
// aborting startup — re-running on an already-migrated database is expected.
// TimescaleEnabled reports whether the timescaledb extension is installed.
// Read-only — used by non-migrating components (scheduler) to decide whether
// hypertable retention is owned by TimescaleDB, without re-running migrations.
func TimescaleEnabled(ctx context.Context, pool *Pool) (bool, error) {
	var enabled bool
	if err := pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'timescaledb')`,
	).Scan(&enabled); err != nil {
		return false, fmt.Errorf("checking timescaledb extension: %w", err)
	}
	return enabled, nil
}

func MigrateTimescale(ctx context.Context, pool *Pool, retentionDays int) (*TimescaleResult, error) {
	res := &TimescaleResult{}

	var available bool
	if err := pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'timescaledb')`,
	).Scan(&available); err != nil {
		return res, fmt.Errorf("checking timescaledb availability: %w", err)
	}
	if !available {
		return res, nil // plain PostgreSQL — stay on flat tables
	}

	if _, err := pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS timescaledb`); err != nil {
		return res, fmt.Errorf("creating timescaledb extension: %w", err)
	}
	res.Enabled = true

	warn := func(format string, args ...any) { res.Warnings = append(res.Warnings, fmt.Sprintf(format, args...)) }
	// try runs a best-effort statement; non-fatal failures (already configured,
	// unsupported on this edition) are recorded as warnings.
	try := func(label, sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			warn("%s: %v", label, err)
		}
	}

	for _, t := range timeseriesTables {
		// Promote to hypertable (chunk = 1 day), migrating any existing rows.
		try("hypertable "+t.table, fmt.Sprintf(
			`SELECT create_hypertable('%s', '%s',
				chunk_time_interval => INTERVAL '1 day',
				if_not_exists => TRUE, migrate_data => TRUE)`, t.table, t.timeCol))

		// Columnar compression segmented by node, ordered by time.
		try("compress-config "+t.table, fmt.Sprintf(
			`ALTER TABLE %s SET (
				timescaledb.compress,
				timescaledb.compress_segmentby = 'cluster_name, node_hostname',
				timescaledb.compress_orderby = '%s DESC')`, t.table, t.timeCol))
		try("compress-policy "+t.table, fmt.Sprintf(
			`SELECT add_compression_policy('%s', INTERVAL '7 days', if_not_exists => TRUE)`, t.table))

		if retentionDays > 0 {
			try("retention-policy "+t.table, fmt.Sprintf(
				`SELECT add_retention_policy('%s', INTERVAL '%d days', if_not_exists => TRUE)`,
				t.table, retentionDays))
		}
	}

	// Hourly rollup of per-node metrics for fast trend charts. CREATE MATERIALIZED
	// VIEW ... WITH (timescaledb.continuous) must run outside a transaction block —
	// safe here because each Exec is its own autocommitted statement.
	try("continuous-aggregate metrics_samples_hourly", `
		CREATE MATERIALIZED VIEW IF NOT EXISTS metrics_samples_hourly
		WITH (timescaledb.continuous) AS
		SELECT cluster_name,
		       node_hostname,
		       time_bucket('1 hour', captured_at) AS bucket,
		       avg(qps)               AS avg_qps,
		       max(qps)               AS max_qps,
		       avg(threads_running)   AS avg_threads_running,
		       max(threads_connected) AS max_threads_connected,
		       max(slow_queries)      AS max_slow_queries
		FROM metrics_samples
		GROUP BY cluster_name, node_hostname, bucket
		WITH NO DATA`)
	try("continuous-aggregate policy", `
		SELECT add_continuous_aggregate_policy('metrics_samples_hourly',
			start_offset => INTERVAL '3 hours',
			end_offset   => INTERVAL '1 hour',
			schedule_interval => INTERVAL '1 hour',
			if_not_exists => TRUE)`)

	return res, nil
}
