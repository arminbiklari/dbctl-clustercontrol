package scheduler

import (
	"context"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// CleanupConfig controls retention for the cleanup tasks.
type CleanupConfig struct {
	// RetentionDays is the default window kept for every data type (default 30).
	RetentionDays int
	// PerType overrides RetentionDays for specific cleanup task keys.
	PerType map[string]int
	// Interval is how often each cleanup task runs (default 24h).
	Interval time.Duration
	// TimescaleEnabled means hypertable-backed tables are pruned by TimescaleDB
	// retention policies, so the matching cleanup tasks no-op.
	TimescaleEnabled bool
}

const (
	defaultRetentionDays = 30
	defaultCleanupEvery  = 24 * time.Hour
)

// cleanupTask is a Maintenance task that prunes one table older than its retention.
type cleanupTask struct {
	key, name, desc string
	interval        time.Duration
	retentionDays   int
	deleteFn        func(context.Context, time.Time) (int64, error)
	hypertable      bool // pruned by Timescale policy when Timescale is enabled
	timescale       bool
}

func (t *cleanupTask) Key() string                    { return t.key }
func (t *cleanupTask) DisplayName() string            { return t.name }
func (t *cleanupTask) Description() string            { return t.desc }
func (t *cleanupTask) Type() string                   { return TypeCleanup }
func (t *cleanupTask) DefaultInterval() time.Duration { return t.interval }

func (t *cleanupTask) Run(ctx context.Context, run *Run) error {
	if t.hypertable && t.timescale {
		return nil // TimescaleDB retention policy owns this table
	}
	cutoff := time.Now().AddDate(0, 0, -t.retentionDays)
	n, err := t.deleteFn(ctx, cutoff)
	if err != nil {
		return err
	}
	run.AddRows(n)
	return nil
}

// NewCleanupTasks builds one cleanup task per data type. Hypertable-backed tables
// no-op when TimescaleDB handles their retention; flat tables (jobs, scheduled-run
// history, reports) are always pruned at the app level.
func NewCleanupTasks(repo store.ClusterRepo, cfg CleanupConfig) []Task {
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = defaultRetentionDays
	}
	if cfg.Interval <= 0 {
		cfg.Interval = defaultCleanupEvery
	}
	retention := func(key string) int {
		if v, ok := cfg.PerType[key]; ok && v > 0 {
			return v
		}
		return cfg.RetentionDays
	}

	specs := []struct {
		key, name, desc string
		fn              func(context.Context, time.Time) (int64, error)
		hypertable      bool
	}{
		{"cleanup_node_status_samples", "Cleanup node-status samples", "Prune node_status_samples past retention", repo.DeleteNodeStatusSamplesBefore, true},
		{"cleanup_metrics_samples", "Cleanup metrics samples", "Prune metrics_samples past retention", repo.DeleteMetricsSamplesBefore, true},
		{"cleanup_innodb_samples", "Cleanup InnoDB samples", "Prune innodb_samples past retention", repo.DeleteInnoDBSamplesBefore, true},
		{"cleanup_slow_query_snapshots", "Cleanup slow-query snapshots", "Prune slow_query_snapshots past retention", repo.DeleteSlowQuerySnapshotsBefore, true},
		{"cleanup_table_stat_snapshots", "Cleanup table-stat snapshots", "Prune table_stat_snapshots past retention", repo.DeleteTableStatSnapshotsBefore, true},
		{"cleanup_index_usage_snapshots", "Cleanup index-usage snapshots", "Prune index_usage_snapshots past retention", repo.DeleteIndexUsageSnapshotsBefore, true},
		{"cleanup_long_running_query_snapshots", "Cleanup long-running queries", "Prune long_running_query_snapshots past retention", repo.DeleteLongRunningQuerySnapshotsBefore, true},
		{"cleanup_lock_snapshots", "Cleanup lock snapshots", "Prune lock_snapshots past retention", repo.DeleteLockSnapshotsBefore, true},
		{"cleanup_pmm_samples", "Cleanup PMM samples", "Prune pmm_samples past retention", repo.DeletePMMSamplesBefore, false},
		{"cleanup_query_digest_metrics", "Cleanup query digest metrics", "Prune query_digest_metrics past retention", repo.DeleteQueryDigestMetricsBefore, false},
		{"cleanup_query_user_metrics", "Cleanup query user metrics", "Prune query_user_metrics past retention", repo.DeleteQueryUserMetricsBefore, false},
		{"cleanup_scheduled_run_history", "Cleanup task-run history", "Prune scheduled_job_runs past retention", repo.DeleteScheduledRunsBefore, false},
		{"cleanup_job_history", "Cleanup operation history", "Prune finished jobs (and their steps) past retention", repo.DeleteJobsBefore, false},
		{"cleanup_reports", "Cleanup reports", "Prune generated reports past retention", repo.DeleteReportsBefore, false},
		{"cleanup_recommendations", "Cleanup recommendations", "Prune stale advisor recommendations past retention (covers nodes the analyzer no longer refreshes)", repo.DeleteRecommendationsBefore, false},
		{"cleanup_ai_performance_scores", "Cleanup AI performance scores", "Prune ai_performance_scores past retention", repo.DeleteAIScoresBefore, false},
		{"cleanup_anomaly_events", "Cleanup anomaly events", "Prune resolved anomaly_events past retention", repo.DeleteAnomalyEventsBefore, false},
	}

	out := make([]Task, 0, len(specs))
	for _, sp := range specs {
		out = append(out, &cleanupTask{
			key:           sp.key,
			name:          sp.name,
			desc:          sp.desc,
			interval:      cfg.Interval,
			retentionDays: retention(sp.key),
			deleteFn:      sp.fn,
			hypertable:    sp.hypertable,
			timescale:     cfg.TimescaleEnabled,
		})
	}
	return out
}
