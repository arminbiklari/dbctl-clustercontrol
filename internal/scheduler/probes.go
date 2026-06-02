package scheduler

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/replication"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// ── cluster_poll: replication/role status + SHOW GLOBAL STATUS, one connection ──
//
// This is the dedup keystone: cluster status and the metrics dashboard both need a
// per-node connection and both read replication state, so they are served by this
// single probe writing both node_status_samples and metrics_samples.
type clusterPollProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
	log      *logger.Logger
}

// NewClusterPollProbe collects per-node status + global-status counters on interval.
func NewClusterPollProbe(repo store.ClusterRepo, interval time.Duration, log *logger.Logger) Probe {
	return &clusterPollProbe{repo: repo, interval: interval, log: log}
}

func (p *clusterPollProbe) Key() string            { return "cluster_poll" }
func (p *clusterPollProbe) Interval() time.Duration { return p.interval }
func (p *clusterPollProbe) Scope() Scope            { return PerNode }
func (p *clusterPollProbe) Cred() CredKind          { return CredReplication }
func (p *clusterPollProbe) RunCluster(context.Context, *Run, *store.Cluster) error {
	return nil
}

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
	if stats, err := fetchGlobalStatus(ctx, client); err == nil {
		ms.Uptime = mget(stats, "Uptime")
		ms.ThreadsConnected = mget(stats, "Threads_connected")
		ms.ThreadsRunning = mget(stats, "Threads_running")
		ms.Questions = mget(stats, "Questions")
		ms.SlowQueries = mget(stats, "Slow_queries")
		if up, ok := stats["Uptime"]; ok && up > 0 {
			if q, ok := stats["Questions"]; ok {
				qps := float64(q) / float64(up)
				ms.QPS = &qps
			}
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

// fetchGlobalStatus runs SHOW GLOBAL STATUS and returns the present counters.
func fetchGlobalStatus(ctx context.Context, client *mysqlclient.NodeClient) (map[string]int64, error) {
	rows, err := client.QueryContext(ctx, queries.ShowGlobalStatusMetrics)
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

// ── slow_query: performance_schema digest snapshots ─────────────────────────────
type slowQueryProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
}

func NewSlowQueryProbe(repo store.ClusterRepo, interval time.Duration) Probe {
	return &slowQueryProbe{repo: repo, interval: interval}
}

func (p *slowQueryProbe) Key() string             { return "slow_query" }
func (p *slowQueryProbe) Interval() time.Duration { return p.interval }
func (p *slowQueryProbe) Scope() Scope            { return PerNode }
func (p *slowQueryProbe) Cred() CredKind          { return CredManagement }
func (p *slowQueryProbe) RunCluster(context.Context, *Run, *store.Cluster) error {
	return nil
}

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

// ── table_stat: information_schema table size/row metrics ────────────────────────
type tableStatProbe struct {
	repo     store.ClusterRepo
	interval time.Duration
}

func NewTableStatProbe(repo store.ClusterRepo, interval time.Duration) Probe {
	return &tableStatProbe{repo: repo, interval: interval}
}

func (p *tableStatProbe) Key() string             { return "table_stat" }
func (p *tableStatProbe) Interval() time.Duration { return p.interval }
func (p *tableStatProbe) Scope() Scope            { return PerNode }
func (p *tableStatProbe) Cred() CredKind          { return CredManagement }
func (p *tableStatProbe) RunCluster(context.Context, *Run, *store.Cluster) error {
	return nil
}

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

func NewIndexUsageProbe(repo store.ClusterRepo, interval time.Duration) Probe {
	return &indexUsageProbe{repo: repo, interval: interval}
}

func (p *indexUsageProbe) Key() string             { return "index_usage" }
func (p *indexUsageProbe) Interval() time.Duration { return p.interval }
func (p *indexUsageProbe) Scope() Scope            { return PerNode }
func (p *indexUsageProbe) Cred() CredKind          { return CredManagement }
func (p *indexUsageProbe) RunCluster(context.Context, *Run, *store.Cluster) error {
	return nil
}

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

// ── shared scan helpers (moved from internal/collector) ─────────────────────────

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
