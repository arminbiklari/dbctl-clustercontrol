package scheduler

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// ── cluster_poll: replication/role status + SHOW GLOBAL STATUS, one connection ──
//
// This is the dedup keystone: cluster status and the metrics dashboard both need a
// per-node connection and both read replication state, so they are served by this
// single collector writing both node_status_samples and metrics_samples.
type clusterPollProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger

	// delta tracking for accurate per-interval QPS. RunNode is invoked from
	// concurrent per-node goroutines (errgroup in runNodeCollectors), so these
	// maps are guarded by mu. Keyed by "cluster/hostname" to avoid collisions
	// between same-named nodes in different clusters.
	mu          sync.Mutex
	prevQueries map[string]int64
	prevAt      map[string]time.Time
}

// NewClusterPollProbe collects per-node status + global-status counters on interval.
func NewClusterPollProbe(repo store.ClusterRepo, interval time.Duration, log *logger.Logger) NodeCollector {
	return &clusterPollProbe{
		repo:        repo,
		interval:    interval,
		log:         log,
		prevQueries: make(map[string]int64),
		prevAt:      make(map[string]time.Time),
	}
}

// qpsDelta records the latest Queries counter for key and returns the QPS since
// the previous sample, or nil when there is no prior sample or the counter reset.
// Safe for concurrent callers (RunNode runs one goroutine per node).
func (p *clusterPollProbe) qpsDelta(key string, cur int64, at time.Time) *float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	var qps *float64
	if prev, hasPrev := p.prevQueries[key]; hasPrev {
		if elapsed := at.Sub(p.prevAt[key]).Seconds(); elapsed > 0 && cur >= prev {
			v := float64(cur-prev) / elapsed
			qps = &v
		}
	}
	p.prevQueries[key] = cur
	p.prevAt[key] = at
	return qps
}

func (p *clusterPollProbe) Key() string         { return "cluster_poll" }
func (p *clusterPollProbe) DisplayName() string { return "Cluster poll" }
func (p *clusterPollProbe) Description() string {
	return "Per-node replication/role status and SHOW GLOBAL STATUS counters"
}
func (p *clusterPollProbe) Type() string                   { return TypeCollection }
func (p *clusterPollProbe) DefaultInterval() time.Duration { return p.interval }
func (p *clusterPollProbe) Cred() CredKind                 { return CredReplication }

func (p *clusterPollProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	at := time.Now()
	ns := &store.NodeStatusSample{ClusterName: clusterName, NodeHostname: node.Hostname, CapturedAt: at}

	if connErr != nil {
		ns.Reachable = false
		ce := connErr.Error()
		ns.ConnectError = &ce
		if err := p.repo.InsertNodeStatusSamples(ctx, []*store.NodeStatusSample{ns}); err == nil {
			run.AddRows(1)
		}
		return nil
	}

	if st, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host); err == nil {
		ns.Reachable = st.Reachable
		role := st.Role
		ns.Role = &role
		ns.IsMaster = st.IsMaster
		if st.ServerVersion != "" {
			sv := st.ServerVersion
			ns.ServerVersion = &sv
		}
		if st.ReplicaStatus != nil {
			sb := st.ReplicaStatus.SecondsBehindSource
			ns.SecondsBehind = &sb
			io := st.ReplicaStatus.IORunning
			ns.IORunning = &io
			sq := st.ReplicaStatus.SQLRunning
			ns.SQLRunning = &sq
			if st.ReplicaStatus.ExecutedGTIDSet != "" {
				ge := st.ReplicaStatus.ExecutedGTIDSet
				ns.GTIDExecuted = &ge
			}
		} else if st.MasterStatus != nil && st.MasterStatus.GTIDSet != "" {
			ge := st.MasterStatus.GTIDSet
			ns.GTIDExecuted = &ge
		}
	} else {
		ns.Reachable = false
		ce := err.Error()
		ns.ConnectError = &ce
	}

	ms := &store.MetricsSample{ClusterName: clusterName, NodeHostname: node.Hostname, CapturedAt: at}
	gotMetrics := false
	if stats, err := fetchGlobalStatus(ctx, client, queries.ShowGlobalStatusMetrics); err == nil {
		ms.Uptime = mget(stats, "Uptime")
		ms.ThreadsConnected = mget(stats, "Threads_connected")
		ms.ThreadsRunning = mget(stats, "Threads_running")
		ms.Questions = mget(stats, "Questions")
		ms.SlowQueries = mget(stats, "Slow_queries")
		// Use Queries (includes replicated SQL thread) for QPS, computed as
		// delta between consecutive polls so it reflects current throughput.
		if cur, ok := stats["Queries"]; ok {
			ms.QPS = p.qpsDelta(clusterName+"/"+node.Hostname, cur, at)
		}
		gotMetrics = true
	} else {
		p.log.Debug().Err(err).Str("node", node.Hostname).Msg("cluster_poll: global status failed")
	}

	var rows int64
	if err := p.repo.InsertNodeStatusSamples(ctx, []*store.NodeStatusSample{ns}); err == nil {
		rows++
	}
	if gotMetrics {
		if err := p.repo.InsertMetricsSamples(ctx, []*store.MetricsSample{ms}); err == nil {
			rows++
		}
	}
	run.AddRows(rows)
	return nil
}

// ── innodb_health: InnoDB buffer-pool + row-operation counters ───────────────────
//
// Shares cluster_poll's replication credential so the scheduler reuses one
// connection per node when both run in the same cycle.
type innodbHealthProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger
}

// NewInnoDBHealthProbe collects InnoDB buffer-pool/row counters on interval.
func NewInnoDBHealthProbe(repo store.ClusterRepo, interval time.Duration, log *logger.Logger) NodeCollector {
	return &innodbHealthProbe{repo: repo, interval: interval, log: log}
}

func (p *innodbHealthProbe) Key() string         { return "innodb_health" }
func (p *innodbHealthProbe) DisplayName() string { return "InnoDB health" }
func (p *innodbHealthProbe) Description() string {
	return "InnoDB buffer-pool hit ratio, page usage, row operations, and deadlocks"
}
func (p *innodbHealthProbe) Type() string                   { return TypeCollection }
func (p *innodbHealthProbe) DefaultInterval() time.Duration { return p.interval }
func (p *innodbHealthProbe) Cred() CredKind                 { return CredReplication }

func (p *innodbHealthProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	stats, err := fetchGlobalStatus(ctx, client, queries.ShowInnoDBMetrics)
	if err != nil {
		return err
	}

	s := &store.InnoDBSample{
		ClusterName:          clusterName,
		NodeHostname:         node.Hostname,
		CapturedAt:           time.Now(),
		BufferPoolPagesTotal: mget(stats, "Innodb_buffer_pool_pages_total"),
		BufferPoolPagesData:  mget(stats, "Innodb_buffer_pool_pages_data"),
		BufferPoolPagesFree:  mget(stats, "Innodb_buffer_pool_pages_free"),
		RowsRead:             mget(stats, "Innodb_rows_read"),
		RowsInserted:         mget(stats, "Innodb_rows_inserted"),
		RowsUpdated:          mget(stats, "Innodb_rows_updated"),
		RowsDeleted:          mget(stats, "Innodb_rows_deleted"),
		Deadlocks:            mget(stats, "Innodb_deadlocks"),
	}
	// Buffer-pool hit ratio = 1 - reads (physical) / read_requests (logical).
	if req, ok := stats["Innodb_buffer_pool_read_requests"]; ok && req > 0 {
		reads := stats["Innodb_buffer_pool_reads"]
		ratio := 1 - float64(reads)/float64(req)
		s.BufferPoolHitRatio = &ratio
	}

	if err := p.repo.InsertInnoDBSample(ctx, s); err != nil {
		return err
	}
	run.AddRows(1)
	return nil
}

// ── replication_lag: lightweight lag/health monitor ─────────────────────────────
//
// A monitoring task (not a sampler): it does not persist time-series rows — coarse
// lag is already captured by cluster_poll. Instead it evaluates current lag/thread
// state against a threshold and fails its run (surfaced as "Error" in the UI) when a
// replica breaches it, so operators get a high-frequency health signal.
type replicationLagProbe struct {
	repo      store.ClusterRepo
	interval  time.Duration
	threshold int64 // seconds behind source that counts as a breach
	log       *logger.Logger
}

// NewReplicationLagProbe builds the lag monitor. thresholdSeconds <= 0 disables the
// lag check (thread-down is still reported).
func NewReplicationLagProbe(repo store.ClusterRepo, interval time.Duration, thresholdSeconds int64, log *logger.Logger) NodeCollector {
	return &replicationLagProbe{repo: repo, interval: interval, threshold: thresholdSeconds, log: log}
}

func (p *replicationLagProbe) Key() string         { return "replication_lag" }
func (p *replicationLagProbe) DisplayName() string { return "Replication lag monitor" }
func (p *replicationLagProbe) Description() string {
	return "Frequent replica lag and IO/SQL thread health check against a threshold"
}
func (p *replicationLagProbe) Type() string                   { return TypeMonitoring }
func (p *replicationLagProbe) DefaultInterval() time.Duration { return p.interval }
func (p *replicationLagProbe) Cred() CredKind                 { return CredReplication }

func (p *replicationLagProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil // reachability is cluster_poll's job
	}
	st, err := replication.FetchNodeStatus(ctx, client, node.Hostname, node.Host)
	if err != nil || st.ReplicaStatus == nil {
		return nil // master or status unavailable — nothing to monitor
	}
	rs := st.ReplicaStatus
	if rs.IORunning != "Yes" || rs.SQLRunning != "Yes" {
		run.AddRows(1)
		return fmt.Errorf("%s: replication threads down (IO=%s SQL=%s)", node.Hostname, rs.IORunning, rs.SQLRunning)
	}
	if p.threshold > 0 && rs.SecondsBehindSource > p.threshold {
		run.AddRows(1)
		return fmt.Errorf("%s: %ds behind source (threshold %ds)", node.Hostname, rs.SecondsBehindSource, p.threshold)
	}
	return nil
}

// ── slow_query: performance_schema digest snapshots ─────────────────────────────
type slowQueryProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
}

func NewSlowQueryProbe(repo store.ClusterRepo, interval time.Duration) NodeCollector {
	return &slowQueryProbe{repo: repo, interval: interval}
}

func (p *slowQueryProbe) Key() string         { return "slow_query" }
func (p *slowQueryProbe) DisplayName() string { return "Slow query digests" }
func (p *slowQueryProbe) Description() string {
	return "performance_schema statement-digest snapshots (latency, rows, missing indexes)"
}
func (p *slowQueryProbe) Type() string                   { return TypeCollection }
func (p *slowQueryProbe) DefaultInterval() time.Duration { return p.interval }
func (p *slowQueryProbe) Cred() CredKind                 { return CredManagement }

func (p *slowQueryProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	rows, err := client.QueryContext(ctx, queries.SelectSlowQueryDigests)
	if err != nil {
		return err
	}
	defer rows.Close()

	now := time.Now()
	var count int64
	for rows.Next() {
		var digest, schemaName, querySample sql.NullString
		var execCount, noIndexUsed, noGoodIndexUsed sql.NullInt64
		var totalLatency, avgLatency, maxLatency, avgRowsExamined, avgRowsSent sql.NullFloat64
		if err := rows.Scan(&digest, &schemaName, &querySample, &execCount, &totalLatency, &avgLatency, &maxLatency, &avgRowsExamined, &avgRowsSent, &noIndexUsed, &noGoodIndexUsed); err != nil {
			continue
		}
		snap := &store.SlowQuerySnapshot{
			ClusterName:        clusterName,
			NodeHostname:       node.Hostname,
			SnapshotAt:         now,
			Digest:             digest.String,
			SchemaName:         nullStr(schemaName),
			QuerySample:        nullStr(querySample),
			ExecCount:          nullInt(execCount),
			TotalLatencyMs:     nullFloat(totalLatency),
			AvgLatencyMs:       nullFloat(avgLatency),
			MaxLatencyMs:       nullFloat(maxLatency),
			AvgRowsExamined:    nullFloat(avgRowsExamined),
			AvgRowsSent:        nullFloat(avgRowsSent),
			SumNoIndexUsed:     nullInt(noIndexUsed),
			SumNoGoodIndexUsed: nullInt(noGoodIndexUsed),
		}
		if err := p.repo.InsertSlowQuerySnapshot(ctx, snap); err == nil {
			count++
		}
	}
	run.AddRows(count)
	return rows.Err()
}

// ── long_running_queries: processlist capture of slow in-flight statements ───────
type longRunningQueryProbe struct {
	repo      store.ClusterRepo
	interval  time.Duration
	threshold int64 // seconds a statement must have been running to be captured
}

// NewLongRunningQueryProbe captures processlist rows running longer than
// thresholdSeconds (default 10 when <= 0).
func NewLongRunningQueryProbe(repo store.ClusterRepo, interval time.Duration, thresholdSeconds int64) NodeCollector {
	if thresholdSeconds <= 0 {
		thresholdSeconds = 10
	}
	return &longRunningQueryProbe{repo: repo, interval: interval, threshold: thresholdSeconds}
}

func (p *longRunningQueryProbe) Key() string         { return "long_running_queries" }
func (p *longRunningQueryProbe) DisplayName() string { return "Long-running queries" }
func (p *longRunningQueryProbe) Description() string {
	return "Captures statements running longer than the threshold for later diagnosis"
}
func (p *longRunningQueryProbe) Type() string                   { return TypeCollection }
func (p *longRunningQueryProbe) DefaultInterval() time.Duration { return p.interval }
func (p *longRunningQueryProbe) Cred() CredKind                 { return CredManagement }

func (p *longRunningQueryProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	rows, err := client.QueryContext(ctx, queries.SelectLongRunningQueries, p.threshold)
	if err != nil {
		return err
	}
	defer rows.Close()

	now := time.Now()
	var snaps []*store.LongRunningQuerySnapshot
	for rows.Next() {
		var id, timeSec sql.NullInt64
		var user, db, command, state, info sql.NullString
		if err := rows.Scan(&id, &user, &db, &command, &timeSec, &state, &info); err != nil {
			continue
		}
		snaps = append(snaps, &store.LongRunningQuerySnapshot{
			ClusterName:  clusterName,
			NodeHostname: node.Hostname,
			CapturedAt:   now,
			ProcessID:    id.Int64,
			DBUser:       nullStr(user),
			DBName:       nullStr(db),
			Command:      nullStr(command),
			TimeSec:      nullInt(timeSec),
			State:        nullStr(state),
			Info:         nullStr(info),
		})
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(snaps) > 0 {
		if err := p.repo.InsertLongRunningQuerySnapshots(ctx, snaps); err != nil {
			return err
		}
		run.AddRows(int64(len(snaps)))
	}
	return nil
}

// ── table_stat: information_schema table size/row metrics ────────────────────────
type tableStatProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
}

func NewTableStatProbe(repo store.ClusterRepo, interval time.Duration) NodeCollector {
	return &tableStatProbe{repo: repo, interval: interval}
}

func (p *tableStatProbe) Key() string         { return "table_stat" }
func (p *tableStatProbe) DisplayName() string { return "Table statistics" }
func (p *tableStatProbe) Description() string {
	return "Per-table size, row count, and free-space snapshots for growth trends"
}
func (p *tableStatProbe) Type() string                   { return TypeCollection }
func (p *tableStatProbe) DefaultInterval() time.Duration { return p.interval }
func (p *tableStatProbe) Cred() CredKind                 { return CredManagement }

func (p *tableStatProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	// Prefer cached data-dictionary stats over an on-access engine refresh.
	_, _ = client.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 86400")

	snaps, err := snapshotTables(ctx, client, clusterName, node.Hostname, time.Now())
	if err != nil {
		return err
	}
	if err := p.repo.InsertTableStatSnapshots(ctx, snaps); err != nil {
		return err
	}
	run.AddRows(int64(len(snaps)))
	return nil
}

// ── index_usage: performance_schema per-index read/write counters ────────────────
type indexUsageProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
}

func NewIndexUsageProbe(repo store.ClusterRepo, interval time.Duration) NodeCollector {
	return &indexUsageProbe{repo: repo, interval: interval}
}

func (p *indexUsageProbe) Key() string         { return "index_usage" }
func (p *indexUsageProbe) DisplayName() string { return "Index usage" }
func (p *indexUsageProbe) Description() string {
	return "Per-index read/write counters to detect unused and write-only indexes"
}
func (p *indexUsageProbe) Type() string                   { return TypeCollection }
func (p *indexUsageProbe) DefaultInterval() time.Duration { return p.interval }
func (p *indexUsageProbe) Cred() CredKind                 { return CredManagement }

func (p *indexUsageProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	snaps, err := snapshotIndexUsage(ctx, client, clusterName, node.Hostname, time.Now())
	if err != nil {
		return err
	}
	if err := p.repo.InsertIndexUsageSnapshots(ctx, snaps); err != nil {
		return err
	}
	run.AddRows(int64(len(snaps)))
	return nil
}

// ── shared scan helpers ─────────────────────────────────────────────────────────

// fetchGlobalStatus runs a SHOW GLOBAL STATUS query and returns the present counters.
func fetchGlobalStatus(ctx context.Context, client *mysqlclient.NodeClient, query string) (map[string]int64, error) {
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int64)
	for rows.Next() {
		var name string
		var raw []byte
		if err := rows.Scan(&name, &raw); err != nil {
			continue
		}
		var v int64
		if _, err := fmt.Sscanf(string(raw), "%d", &v); err == nil {
			out[name] = v
		}
	}
	return out, rows.Err()
}

// mget returns a pointer to the named counter, or nil when absent.
func mget(m map[string]int64, key string) *int64 {
	if v, ok := m[key]; ok {
		return &v
	}
	return nil
}

func snapshotTables(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname string, at time.Time) ([]*store.TableStatSnapshot, error) {
	rows, err := client.QueryContext(ctx, queries.SelectTableStatsAll)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []*store.TableStatSnapshot
	for rows.Next() {
		var schema, table string
		var engine sql.NullString
		var tableRows, avgRowLen, dataLen, indexLen, dataFree, autoInc sql.NullInt64
		if err := rows.Scan(&schema, &table, &engine, &tableRows, &avgRowLen,
			&dataLen, &indexLen, &dataFree, &autoInc); err != nil {
			return nil, err
		}
		snaps = append(snaps, &store.TableStatSnapshot{
			ClusterName:   clusterName,
			NodeHostname:  hostname,
			SchemaName:    schema,
			TableName:     table,
			CapturedAt:    at,
			Engine:        nullStr(engine),
			RowCount:      nullInt(tableRows),
			AvgRowLength:  nullInt(avgRowLen),
			DataLength:    nullInt(dataLen),
			IndexLength:   nullInt(indexLen),
			DataFree:      nullInt(dataFree),
			AutoIncrement: nullInt(autoInc),
		})
	}
	return snaps, rows.Err()
}

func snapshotIndexUsage(ctx context.Context, client *mysqlclient.NodeClient, clusterName, hostname string, at time.Time) ([]*store.IndexUsageSnapshot, error) {
	rows, err := client.QueryContext(ctx, queries.SelectIndexUsageAll)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []*store.IndexUsageSnapshot
	for rows.Next() {
		var schema, table, index string
		var fetch, insert, update, del sql.NullInt64
		if err := rows.Scan(&schema, &table, &index, &fetch, &insert, &update, &del); err != nil {
			return nil, err
		}
		snaps = append(snaps, &store.IndexUsageSnapshot{
			ClusterName:  clusterName,
			NodeHostname: hostname,
			SchemaName:   schema,
			TableName:    table,
			IndexName:    index,
			CapturedAt:   at,
			RowsRead:     nullInt(fetch),
			RowsInserted: nullInt(insert),
			RowsUpdated:  nullInt(update),
			RowsDeleted:  nullInt(del),
		})
	}
	return snaps, rows.Err()
}

func nullStr(ns sql.NullString) *string {
	if ns.Valid {
		return &ns.String
	}
	return nil
}

func nullInt(ni sql.NullInt64) *int64 {
	if ni.Valid {
		return &ni.Int64
	}
	return nil
}

func nullFloat(nf sql.NullFloat64) *float64 {
	if nf.Valid {
		return &nf.Float64
	}
	return nil
}

// lockSnapshotInserter is the minimal repo surface the lock_monitor probe needs.
// Using a narrow interface keeps the probe testable without the full ClusterRepo.
type lockSnapshotInserter interface {
	InsertLockSnapshot(ctx context.Context, s *store.LockSnapshot) error
}

// ── lock_monitor: InnoDB lock wait graph + deadlock delta ────────────────────────
//
// Queries performance_schema.data_lock_waits on MySQL 8.0+ and falls back to
// information_schema.INNODB_LOCK_WAITS on MySQL 5.7 / MariaDB 10.x. Uses the
// management credential because performance_schema requires PROCESS privilege.
type lockMonitorProbe struct {
	repo     lockSnapshotInserter
	interval time.Duration
	log      *logger.Logger
	// prevDeadlocks tracks last Innodb_deadlocks per "cluster/hostname".
	// RunNode runs from concurrent per-node goroutines, so mu guards the map.
	mu            sync.Mutex
	prevDeadlocks map[string]int64
}

// NewLockMonitorProbe collects lock wait state and deadlock deltas on interval.
// repo must implement lockSnapshotInserter (store.ClusterRepo satisfies this).
func NewLockMonitorProbe(repo lockSnapshotInserter, interval time.Duration, log *logger.Logger) NodeCollector {
	return &lockMonitorProbe{
		repo:          repo,
		interval:      interval,
		log:           log,
		prevDeadlocks: make(map[string]int64),
	}
}

// deadlockDelta records the latest Innodb_deadlocks counter for key and returns
// the delta since the previous sample, or nil when there is no prior sample or
// the counter reset. Safe for concurrent callers (one goroutine per node).
func (p *lockMonitorProbe) deadlockDelta(key string, cur int64) *int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	var delta *int64
	if prev, hasPrev := p.prevDeadlocks[key]; hasPrev && cur >= prev {
		d := cur - prev
		delta = &d
	}
	p.prevDeadlocks[key] = cur
	return delta
}

func (p *lockMonitorProbe) Key() string         { return "lock_monitor" }
func (p *lockMonitorProbe) DisplayName() string { return "Lock monitor" }
func (p *lockMonitorProbe) Description() string {
	return "Captures InnoDB lock wait chains and deadlock rate per node"
}
func (p *lockMonitorProbe) Type() string                   { return TypeMonitoring }
func (p *lockMonitorProbe) DefaultInterval() time.Duration { return p.interval }
func (p *lockMonitorProbe) Cred() CredKind                 { return CredManagement }

func (p *lockMonitorProbe) RunNode(ctx context.Context, run *Run, clusterName string, node *store.Node, client *mysqlclient.NodeClient, connErr error) error {
	if connErr != nil {
		return nil
	}
	at := time.Now()
	snap := &store.LockSnapshot{
		ClusterName:  clusterName,
		NodeHostname: node.Hostname,
		CapturedAt:   at,
	}

	// Deadlock delta (uses the same ShowInnoDBMetrics path as innodb_health).
	if stats, err := fetchGlobalStatus(ctx, client, queries.ShowInnoDBMetrics); err == nil {
		if cur, ok := stats["Innodb_deadlocks"]; ok {
			snap.DeadlocksDelta = p.deadlockDelta(clusterName+"/"+node.Hostname, cur)
		}
	}

	// Active transaction count.
	var activeTrx int
	if err := client.QueryRowContext(ctx, queries.SelectActiveTrxCount).Scan(&activeTrx); err == nil {
		snap.ActiveTrx = &activeTrx
	}

	// Lock wait graph — try MySQL 8.0+/MariaDB 10.6+ first, then 5.7 fallback,
	// then the universal INNODB_TRX fallback for MariaDB 10.5+ which removed
	// INNODB_LOCK_WAITS and INNODB_LOCKS.
	waits, err := p.fetchLockWaits(ctx, client, queries.SelectDataLockWaits8)
	if err != nil {
		waits, err = p.fetchLockWaits(ctx, client, queries.SelectInnoDBLockWaits57)
	}
	if err != nil {
		waits, err = p.fetchLockWaits(ctx, client, queries.SelectInnoDBTrxWaits)
		if err != nil {
			p.log.Debug().Err(err).Str("node", node.Hostname).Msg("lock_monitor: all lock wait queries failed")
		}
	}

	snap.LockWaits = waits

	// Derive blocked_trx and max_wait_age from the wait list.
	waiters := make(map[int64]struct{})
	maxAge := 0
	for _, w := range waits {
		waiters[w.WaiterPID] = struct{}{}
		if w.WaitAgeSec > maxAge {
			maxAge = w.WaitAgeSec
		}
	}
	blocked := len(waiters)
	snap.BlockedTrx = &blocked
	snap.MaxWaitAgeSec = &maxAge

	if err := p.repo.InsertLockSnapshot(ctx, snap); err != nil {
		return fmt.Errorf("insert lock snapshot: %w", err)
	}
	run.AddRows(1)
	return nil
}

func (p *lockMonitorProbe) fetchLockWaits(ctx context.Context, client *mysqlclient.NodeClient, q string) ([]store.LockWait, error) {
	rows, err := client.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []store.LockWait
	for rows.Next() {
		var w store.LockWait
		if err := rows.Scan(&w.WaiterPID, &w.BlockerPID, &w.Schema, &w.Table,
			&w.LockType, &w.LockMode, &w.WaiterQuery, &w.BlockerQuery, &w.WaitAgeSec); err != nil {
			continue
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
