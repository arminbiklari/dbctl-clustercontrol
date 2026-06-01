// Package collector runs a background loop that periodically captures MySQL
// metrics into PostgreSQL so the UI can show trends without re-querying MySQL on
// every view and the performance advisor has history to analyze.
package collector

import (
	"context"
	"database/sql"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/credentials"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/logger"
	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
)

// Config controls collection cadence and retention.
type Config struct {
	StatusInterval time.Duration // slow-query snapshot cadence
	SchemaInterval time.Duration // table-stat snapshot cadence
	Retention      time.Duration // delete snapshots older than this
}

// Collector periodically snapshots cluster metrics to PostgreSQL.
type Collector struct {
	repo    store.ClusterRepo
	factory *mysqlclient.NodeClientFactory
	creds   credentials.Provider
	log     *logger.Logger
	cfg     Config
}

// New builds a Collector.
func New(repo store.ClusterRepo, factory *mysqlclient.NodeClientFactory, creds credentials.Provider, log *logger.Logger, cfg Config) *Collector {
	return &Collector{repo: repo, factory: factory, creds: creds, log: log, cfg: cfg}
}

// Run blocks until ctx is cancelled, collecting on the configured intervals.
func (c *Collector) Run(ctx context.Context) {
	c.log.Info().
		Dur("status_interval", c.cfg.StatusInterval).
		Dur("schema_interval", c.cfg.SchemaInterval).
		Dur("retention", c.cfg.Retention).
		Msg("metrics collector started")

	statusTick := time.NewTicker(c.cfg.StatusInterval)
	schemaTick := time.NewTicker(c.cfg.SchemaInterval)
	defer statusTick.Stop()
	defer schemaTick.Stop()

	// Seed immediately so trends are populated without waiting a full interval.
	c.collectSlowQueries(ctx)
	c.collectTableStats(ctx)
	c.collectIndexUsage(ctx)
	c.cleanup(ctx)

	for {
		select {
		case <-ctx.Done():
			c.log.Info().Msg("metrics collector stopping")
			return
		case <-statusTick.C:
			c.collectSlowQueries(ctx)
		case <-schemaTick.C:
			c.collectTableStats(ctx)
			c.collectIndexUsage(ctx)
			c.cleanup(ctx)
		}
	}
}

// forEachNode connects to every node of every cluster and invokes fn. Connection
// and credential errors are logged and skipped so one bad node never stalls the loop.
func (c *Collector) forEachNode(ctx context.Context, fn func(ctx context.Context, clusterName, hostname string, client *mysqlclient.NodeClient)) {
	summaries, err := c.repo.List(ctx)
	if err != nil {
		c.log.Warn().Err(err).Msg("collector: list clusters failed")
		return
	}
	for _, sum := range summaries {
		if ctx.Err() != nil {
			return
		}
		cl, err := c.repo.Get(ctx, sum.Name)
		if err != nil {
			c.log.Warn().Err(err).Str("cluster", sum.Name).Msg("collector: get cluster failed")
			continue
		}
		mgmtUser, mgmtPwd, err := c.creds.GetManagementPassword(ctx, cl)
		if err != nil {
			c.log.Warn().Err(err).Str("cluster", cl.Name).Msg("collector: credential error")
			continue
		}

		for _, node := range cl.Nodes {
			if ctx.Err() != nil {
				credentials.ZeroBytes(mgmtPwd)
				return
			}
			c.withNode(ctx, cl.Name, node, mgmtUser, mgmtPwd, fn)
		}
		credentials.ZeroBytes(mgmtPwd)
	}
}

// withNode opens a short-lived connection to a single node and runs fn.
func (c *Collector) withNode(parent context.Context, clusterName string, node *store.Node, user string, pwd []byte, fn func(ctx context.Context, clusterName, hostname string, client *mysqlclient.NodeClient)) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	client, err := c.factory.Connect(ctx, mysqlclient.NodeAddr{
		Hostname: node.Hostname,
		Host:     node.Host,
		Port:     node.Port,
	}, user, pwd)
	if err != nil {
		c.log.Debug().Err(err).Str("cluster", clusterName).Str("node", node.Hostname).Msg("collector: connect failed")
		return
	}
	defer client.Close()
	fn(ctx, clusterName, node.Hostname, client)
}

// collectSlowQueries snapshots performance_schema slow-query digests for every node.
func (c *Collector) collectSlowQueries(ctx context.Context) {
	c.forEachNode(ctx, func(ctx context.Context, clusterName, hostname string, client *mysqlclient.NodeClient) {
		rows, err := client.QueryContext(ctx, queries.SelectSlowQueryDigests)
		if err != nil {
			c.log.Debug().Err(err).Str("node", hostname).Msg("collector: slow-query query failed")
			return
		}
		defer rows.Close()

		now := time.Now()
		count := 0
		for rows.Next() {
			var digest, schemaName, querySample sql.NullString
			var execCount, noIndexUsed, noGoodIndexUsed sql.NullInt64
			var totalLatency, avgLatency, maxLatency, avgRowsExamined, avgRowsSent sql.NullFloat64
			if err := rows.Scan(&digest, &schemaName, &querySample, &execCount, &totalLatency, &avgLatency, &maxLatency, &avgRowsExamined, &avgRowsSent, &noIndexUsed, &noGoodIndexUsed); err != nil {
				continue
			}
			snap := &store.SlowQuerySnapshot{
				ClusterName:        clusterName,
				NodeHostname:       hostname,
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
			if err := c.repo.InsertSlowQuerySnapshot(ctx, snap); err != nil {
				c.log.Debug().Err(err).Msg("collector: insert slow-query snapshot failed")
				continue
			}
			count++
		}
		if count > 0 {
			c.log.Debug().Str("cluster", clusterName).Str("node", hostname).Int("digests", count).Msg("collector: slow-query snapshot")
		}
	})
}

// collectTableStats snapshots table size/row metrics for every user schema on
// every node using a single information_schema scan per node.
func (c *Collector) collectTableStats(ctx context.Context) {
	c.forEachNode(ctx, func(ctx context.Context, clusterName, hostname string, client *mysqlclient.NodeClient) {
		// Prefer cached data-dictionary stats over an on-access engine refresh.
		_, _ = client.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 86400")

		snaps, err := snapshotTables(ctx, client, clusterName, hostname, time.Now())
		if err != nil {
			c.log.Debug().Err(err).Str("node", hostname).Msg("collector: table stats query failed")
			return
		}
		if err := c.repo.InsertTableStatSnapshots(ctx, snaps); err != nil {
			c.log.Debug().Err(err).Msg("collector: insert table-stat snapshots failed")
			return
		}
		if len(snaps) > 0 {
			c.log.Debug().Str("cluster", clusterName).Str("node", hostname).Int("tables", len(snaps)).Msg("collector: table-stat snapshot")
		}
	})
}

// collectIndexUsage snapshots per-index read/write counters for every user schema
// on every node using a single performance_schema scan per node.
func (c *Collector) collectIndexUsage(ctx context.Context) {
	c.forEachNode(ctx, func(ctx context.Context, clusterName, hostname string, client *mysqlclient.NodeClient) {
		snaps, err := snapshotIndexUsage(ctx, client, clusterName, hostname, time.Now())
		if err != nil {
			c.log.Debug().Err(err).Str("node", hostname).Msg("collector: index-usage query failed")
			return
		}
		if err := c.repo.InsertIndexUsageSnapshots(ctx, snaps); err != nil {
			c.log.Debug().Err(err).Msg("collector: insert index-usage snapshots failed")
			return
		}
		if len(snaps) > 0 {
			c.log.Debug().Str("cluster", clusterName).Str("node", hostname).Int("indexes", len(snaps)).Msg("collector: index-usage snapshot")
		}
	})
}

// cleanup applies the retention policy to all snapshot tables.
func (c *Collector) cleanup(ctx context.Context) {
	if c.cfg.Retention <= 0 {
		return
	}
	cutoff := time.Now().Add(-c.cfg.Retention)
	if n, err := c.repo.DeleteTableStatSnapshotsBefore(ctx, cutoff); err != nil {
		c.log.Debug().Err(err).Msg("collector: table-stat retention cleanup failed")
	} else if n > 0 {
		c.log.Info().Int64("deleted", n).Msg("collector: pruned old table-stat snapshots")
	}
	if n, err := c.repo.DeleteSlowQuerySnapshotsBefore(ctx, cutoff); err != nil {
		c.log.Debug().Err(err).Msg("collector: slow-query retention cleanup failed")
	} else if n > 0 {
		c.log.Info().Int64("deleted", n).Msg("collector: pruned old slow-query snapshots")
	}
	if n, err := c.repo.DeleteIndexUsageSnapshotsBefore(ctx, cutoff); err != nil {
		c.log.Debug().Err(err).Msg("collector: index-usage retention cleanup failed")
	} else if n > 0 {
		c.log.Info().Int64("deleted", n).Msg("collector: pruned old index-usage snapshots")
	}
}

// ── query helpers ──────────────────────────────────────────────────────────────

// snapshotTables captures size/row metrics for every base table on the node in a
// single information_schema query.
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

// snapshotIndexUsage captures per-index read/write counters for every secondary
// index on the node in a single performance_schema query.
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
