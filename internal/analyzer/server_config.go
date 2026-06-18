package analyzer

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"time"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
)

// configVariableKeys is the whitelist of tuning variables snapshotted for the
// Smart Advisor. A whitelist keeps the blob small (token budget) and guarantees
// no credential-bearing variable can ever be persisted or sent to a model.
var configVariableKeys = []string{
	"version", "version_comment",
	"innodb_buffer_pool_size", "innodb_buffer_pool_instances",
	"innodb_log_file_size", "innodb_redo_log_capacity", "innodb_log_buffer_size",
	"innodb_flush_log_at_trx_commit", "innodb_flush_method",
	"innodb_io_capacity", "innodb_io_capacity_max", "innodb_thread_concurrency",
	"innodb_file_per_table", "innodb_lock_wait_timeout",
	"max_connections", "thread_cache_size",
	"table_open_cache", "table_definition_cache", "open_files_limit",
	"tmp_table_size", "max_heap_table_size",
	"sort_buffer_size", "join_buffer_size", "read_rnd_buffer_size", "key_buffer_size",
	"sync_binlog", "binlog_format", "binlog_expire_logs_seconds", "expire_logs_days",
	"slow_query_log", "long_query_time", "log_queries_not_using_indexes",
	"performance_schema", "max_allowed_packet",
	"wait_timeout", "interactive_timeout",
	"gtid_mode", "transaction_isolation", "tx_isolation",
	"default_storage_engine", "character_set_server", "collation_server", "sql_mode",
}

// configStatusKeys is the whitelist of GLOBAL STATUS counters used to derive
// usage ratios. Raw counters are kept too so the model can do its own math.
var configStatusKeys = []string{
	"Uptime",
	"Threads_connected", "Threads_running", "Threads_created",
	"Connections", "Max_used_connections", "Aborted_connects", "Aborted_clients",
	"Questions", "Slow_queries",
	"Created_tmp_tables", "Created_tmp_disk_tables",
	"Select_full_join", "Select_scan", "Sort_merge_passes",
	"Opened_tables", "Open_tables", "Table_open_cache_hits", "Table_open_cache_misses",
	"Innodb_buffer_pool_reads", "Innodb_buffer_pool_read_requests", "Innodb_buffer_pool_wait_free",
	"Innodb_log_waits", "Innodb_os_log_written",
	"Innodb_row_lock_waits", "Innodb_row_lock_time_avg",
	"Binlog_cache_use", "Binlog_cache_disk_use",
	"Key_reads", "Key_read_requests",
	"Bytes_received", "Bytes_sent",
}

// serverConfigWire is the JSON contract persisted to advisor_node_meta.server_config
// (ANALYZER writes, HTTP SERVER reads it into the Smart Advisor evidence bundle).
type serverConfigWire struct {
	CollectedAt   string             `json:"collected_at"`
	UptimeSeconds int64              `json:"uptime_seconds"`
	Variables     map[string]string  `json:"variables"`
	Status        map[string]int64   `json:"status"`
	Usage         map[string]float64 `json:"usage"`
}

// collectServerConfig snapshots whitelisted tuning variables + status counters
// and derives usage ratios (cache hit rates, connection headroom, write rates)
// so the model can judge whether the configuration matches the actual workload.
// Best-effort: returns nil when the queries fail.
func (a *Analyzer) collectServerConfig(ctx context.Context, client *mysqlclient.NodeClient) []byte {
	vars := a.readNameValue(ctx, client, "SHOW GLOBAL VARIABLES")
	status := a.readNameValue(ctx, client, "SHOW GLOBAL STATUS")
	if len(vars) == 0 || len(status) == 0 {
		return nil
	}

	wire := serverConfigWire{
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Variables:   map[string]string{},
		Status:      map[string]int64{},
		Usage:       map[string]float64{},
	}
	for _, k := range configVariableKeys {
		if v, ok := vars[k]; ok {
			wire.Variables[k] = v
		}
	}
	stat := func(k string) (int64, bool) {
		v, ok := status[k]
		if !ok {
			return 0, false
		}
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil
	}
	for _, k := range configStatusKeys {
		if n, ok := stat(k); ok {
			wire.Status[k] = n
		}
	}

	uptime, _ := stat("Uptime")
	wire.UptimeSeconds = uptime

	ratio := func(name string, num, den float64) {
		if den > 0 {
			wire.Usage[name] = math.Round(num/den*10000) / 100 // percent, 2 decimals
		}
	}
	perHour := func(name string, count float64) {
		if uptime > 0 {
			wire.Usage[name] = math.Round(count/float64(uptime)*3600*100) / 100
		}
	}

	bpReads, _ := stat("Innodb_buffer_pool_reads")
	bpReqs, _ := stat("Innodb_buffer_pool_read_requests")
	ratio("buffer_pool_miss_pct", float64(bpReads), float64(bpReqs))

	tmpDisk, _ := stat("Created_tmp_disk_tables")
	tmpAll, _ := stat("Created_tmp_tables")
	ratio("tmp_disk_table_pct", float64(tmpDisk), float64(tmpAll))

	maxUsed, _ := stat("Max_used_connections")
	if mc, err := strconv.ParseFloat(vars["max_connections"], 64); err == nil {
		ratio("connection_usage_pct", float64(maxUsed), mc)
	}

	created, _ := stat("Threads_created")
	conns, _ := stat("Connections")
	ratio("thread_cache_miss_pct", float64(created), float64(conns))

	cacheHits, _ := stat("Table_open_cache_hits")
	cacheMiss, _ := stat("Table_open_cache_misses")
	ratio("table_cache_miss_pct", float64(cacheMiss), float64(cacheHits+cacheMiss))

	binlogUse, _ := stat("Binlog_cache_use")
	binlogDisk, _ := stat("Binlog_cache_disk_use")
	ratio("binlog_cache_disk_pct", float64(binlogDisk), float64(binlogUse))

	if uptime > 0 {
		questions, _ := stat("Questions")
		wire.Usage["qps"] = math.Round(float64(questions)/float64(uptime)*100) / 100

		redoWritten, _ := stat("Innodb_os_log_written")
		wire.Usage["redo_bytes_per_hour"] = math.Round(float64(redoWritten) / float64(uptime) * 3600)
	}
	slow, _ := stat("Slow_queries")
	perHour("slow_queries_per_hour", float64(slow))
	fullJoin, _ := stat("Select_full_join")
	perHour("full_joins_per_hour", float64(fullJoin))
	sortMerge, _ := stat("Sort_merge_passes")
	perHour("sort_merge_passes_per_hour", float64(sortMerge))
	logWaits, _ := stat("Innodb_log_waits")
	perHour("innodb_log_waits_per_hour", float64(logWaits))
	rowLockWaits, _ := stat("Innodb_row_lock_waits")
	perHour("row_lock_waits_per_hour", float64(rowLockWaits))

	out, err := json.Marshal(wire)
	if err != nil {
		return nil
	}
	return out
}

// readNameValue runs a two-column (name, value) SHOW statement into a map.
func (a *Analyzer) readNameValue(ctx context.Context, client *mysqlclient.NodeClient, query string) map[string]string {
	rows, err := client.QueryContext(ctx, query)
	if err != nil {
		a.log.Debug().Err(err).Str("query", query).Msg("analyzer: server config query failed")
		return nil
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			continue
		}
		out[name] = value
	}
	return out
}
