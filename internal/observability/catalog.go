package observability

// MetricDefinition describes one stable dbctl metric contract. It is the v1
// source of truth for dashboards, alert rules, and future exports.
type MetricDefinition struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Unit        string   `json:"unit"`
	Source      string   `json:"source"`
	Table       string   `json:"table"`
	Dimensions  []string `json:"dimensions"`
	Description string   `json:"description"`
}

// Catalog returns the curated v1 metric set. Names are stable API identifiers;
// add new metrics instead of renaming existing ones.
func Catalog() []MetricDefinition {
	return []MetricDefinition{
		{
			Name: "mysql.node.reachable", DisplayName: "Node reachable", Unit: "boolean",
			Source: "cluster_poll", Table: "node_status_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "Whether the scheduler could connect to the MySQL node during the latest poll.",
		},
		{
			Name: "mysql.replication.lag_seconds", DisplayName: "Replication lag", Unit: "seconds",
			Source: "cluster_poll", Table: "node_status_samples",
			Dimensions:  []string{"cluster", "node", "role"},
			Description: "Seconds_Behind_Master/Replica captured for replicas; nil for writers.",
		},
		{
			Name: "mysql.connections.current", DisplayName: "Threads connected", Unit: "connections",
			Source: "cluster_poll", Table: "metrics_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "Current connected client thread count from SHOW GLOBAL STATUS.",
		},
		{
			Name: "mysql.threads.running", DisplayName: "Threads running", Unit: "threads",
			Source: "cluster_poll", Table: "metrics_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "Currently executing MySQL threads from SHOW GLOBAL STATUS.",
		},
		{
			Name: "mysql.queries.rate", DisplayName: "Query throughput", Unit: "queries_per_second",
			Source: "cluster_poll", Table: "metrics_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "Delta-based QPS derived from the global Queries counter.",
		},
		{
			Name: "mysql.slow_queries.count", DisplayName: "Slow queries", Unit: "queries",
			Source: "cluster_poll", Table: "metrics_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "Global Slow_queries counter snapshot.",
		},
		{
			Name: "mysql.innodb.buffer_pool_hit_ratio", DisplayName: "Buffer pool hit ratio", Unit: "ratio",
			Source: "innodb_health", Table: "innodb_samples",
			Dimensions:  []string{"cluster", "node"},
			Description: "InnoDB buffer pool read hit ratio when available.",
		},
		{
			Name: "mysql.locks.waiting", DisplayName: "Waiting locks", Unit: "locks",
			Source: "lock_monitor", Table: "lock_snapshots",
			Dimensions:  []string{"cluster", "node", "schema"},
			Description: "Current lock waits captured from InnoDB/performance_schema lock views.",
		},
		{
			Name: "mysql.deadlocks.count", DisplayName: "Deadlocks", Unit: "deadlocks",
			Source: "lock_monitor", Table: "lock_snapshots",
			Dimensions:  []string{"cluster", "node"},
			Description: "Deadlock evidence captured by lock monitor snapshots.",
		},
		{
			Name: "mysql.query.count", DisplayName: "Query executions", Unit: "queries",
			Source: "query_analytics", Table: "query_digest_metrics",
			Dimensions:  []string{"cluster", "node", "schema", "digest"},
			Description: "Per-bucket delta of query executions by normalized digest.",
		},
		{
			Name: "mysql.query.time", DisplayName: "Query time", Unit: "milliseconds",
			Source: "query_analytics", Table: "query_digest_metrics",
			Dimensions:  []string{"cluster", "node", "schema", "digest"},
			Description: "Per-bucket delta of total query execution time by digest.",
		},
		{
			Name: "mysql.query.rows_examined", DisplayName: "Rows examined", Unit: "rows",
			Source: "query_analytics", Table: "query_digest_metrics",
			Dimensions:  []string{"cluster", "node", "schema", "digest"},
			Description: "Rows examined by a normalized query digest in the bucket.",
		},
		{
			Name: "mysql.query.no_index_used", DisplayName: "No-index executions", Unit: "queries",
			Source: "query_analytics", Table: "query_digest_metrics",
			Dimensions:  []string{"cluster", "node", "schema", "digest"},
			Description: "Executions where MySQL reported no usable index.",
		},
		{
			Name: "mysql.table.size", DisplayName: "Table size", Unit: "bytes",
			Source: "table_stat", Table: "table_stat_snapshots",
			Dimensions:  []string{"cluster", "node", "schema", "table"},
			Description: "Data plus index bytes captured from information_schema tables.",
		},
		{
			Name: "mysql.index.rows_read", DisplayName: "Index rows read", Unit: "rows",
			Source: "index_usage", Table: "index_usage_snapshots",
			Dimensions:  []string{"cluster", "node", "schema", "table", "index"},
			Description: "Rows read through an index, used for unused/write-only index analysis.",
		},
		{
			Name: "mysql.binlog.checkpoint_age", DisplayName: "Binlog checkpoint age", Unit: "seconds",
			Source: "binlog_checkpoint", Table: "binlog_checkpoints",
			Dimensions:  []string{"cluster", "node"},
			Description: "Age of the latest GTID/binlog checkpoint used for failover loss-risk checks.",
		},
	}
}
