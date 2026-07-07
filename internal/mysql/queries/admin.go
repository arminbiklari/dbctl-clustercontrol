package queries

import (
	"fmt"
	"strings"
)

// Variable queries
const (
	ShowAllGlobalVariables  = "SHOW GLOBAL VARIABLES"
	ShowGlobalVariablesLike = "SHOW GLOBAL VARIABLES LIKE ?"
)

func BuildSetGlobalVariable(name, val string) string {
	return fmt.Sprintf("SET GLOBAL %s = '%s'", escapeSQLIdent(name), escapeSQL(val))
}

// Process management
const ShowFullProcessList = `
SELECT
	ID, USER, HOST, DB, COMMAND, TIME, STATE, INFO, TIME_MS, ROWS_SENT, ROWS_EXAMINED
FROM information_schema.PROCESSLIST
ORDER BY TIME DESC
`

func BuildKillConnection(id int64) string {
	return fmt.Sprintf("KILL CONNECTION %d", id)
}

func BuildKillQuery(id int64) string {
	return fmt.Sprintf("KILL QUERY %d", id)
}

// Schema queries
const ShowDatabases = "SHOW DATABASES WHERE `Database` NOT IN ('information_schema', 'mysql', 'performance_schema', 'sys')"

func BuildShowTableStatus(db string) string {
	return fmt.Sprintf("SHOW TABLE STATUS FROM %s", escapeSQLIdent(db))
}

func BuildShowIndexFrom(db, table string) string {
	return fmt.Sprintf("SHOW INDEX FROM %s.%s", escapeSQLIdent(db), escapeSQLIdent(table))
}

func BuildShowCreateTable(db, table string) string {
	return fmt.Sprintf("SHOW CREATE TABLE %s.%s", escapeSQLIdent(db), escapeSQLIdent(table))
}

// InnoDB engine status
const ShowEngineInnoDBStatus = "SHOW ENGINE INNODB STATUS"

// systemSchemas is the SQL IN-list of schemas the advisor ignores.
const systemSchemas = "'information_schema','mysql','performance_schema','sys'"

// BuildAdvisorTableStats returns one query (and args) yielding size/row metrics
// plus a has_pk flag for every base table — replacing per-database SHOW TABLE
// STATUS with a single data-dictionary scan. An empty db means all schemas.
func BuildAdvisorTableStats(db string) (string, []interface{}) {
	q := `
SELECT t.TABLE_SCHEMA, t.TABLE_NAME, t.ENGINE, t.TABLE_ROWS,
       t.DATA_LENGTH, t.INDEX_LENGTH, t.DATA_FREE,
       (c.CONSTRAINT_NAME IS NOT NULL) AS has_pk
FROM information_schema.TABLES t
LEFT JOIN information_schema.TABLE_CONSTRAINTS c
  ON c.TABLE_SCHEMA = t.TABLE_SCHEMA
 AND c.TABLE_NAME = t.TABLE_NAME
 AND c.CONSTRAINT_TYPE = 'PRIMARY KEY'
WHERE t.TABLE_TYPE = 'BASE TABLE'
  AND t.TABLE_SCHEMA NOT IN (` + systemSchemas + `)`
	var args []interface{}
	if db != "" {
		q += " AND t.TABLE_SCHEMA = ?"
		args = append(args, db)
	}
	return q, args
}

// BuildAdvisorIndexColumns returns one query (and args) listing index columns for
// every table, ordered so callers can group by index — replacing per-table SHOW
// INDEX. An empty db means all schemas.
func BuildAdvisorIndexColumns(db string) (string, []interface{}) {
	q := `
SELECT TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX, COLUMN_NAME, NON_UNIQUE
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA NOT IN (` + systemSchemas + `)`
	var args []interface{}
	if db != "" {
		q += " AND TABLE_SCHEMA = ?"
		args = append(args, db)
	}
	q += " ORDER BY TABLE_SCHEMA, TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX"
	return q, args
}

// SelectTableStatsAll returns size/row metrics for every base table across all
// user schemas in a single data-dictionary scan — used by the background
// collector instead of per-database SHOW TABLE STATUS.
const SelectTableStatsAll = `
SELECT TABLE_SCHEMA, TABLE_NAME, ENGINE, TABLE_ROWS, AVG_ROW_LENGTH,
       DATA_LENGTH, INDEX_LENGTH, DATA_FREE, AUTO_INCREMENT
FROM information_schema.TABLES
WHERE TABLE_TYPE = 'BASE TABLE'
  AND TABLE_SCHEMA NOT IN (` + systemSchemas + `)`

// Slow query performance_schema query. SUM_NO_INDEX_USED / SUM_NO_GOOD_INDEX_USED
// are the engine's own "this digest ran without a usable index" counters — the
// strongest "add an index" signal — available on MySQL 5.7+/8.x.
//
// Two noise categories are excluded so the results show actionable application queries:
//
//  1. TCL (START TRANSACTION, COMMIT, ROLLBACK, BEGIN, SAVEPOINT, XA): these
//     accumulate enormous total time at 0.1 ms average and carry no optimization signal.
//     Filtered via DIGEST_TEXT (normalized form) for correctness.
//
//  2. System-schema connections (SCHEMA_NAME IN mysql/information_schema/performance_schema/sys):
//     queries run by monitoring tools, DBA scripts, and MySQL internals against the
//     mysql.slow_log table or information_schema views dominate total-time rankings on
//     busy clusters but are not application queries.
//     NULL SCHEMA_NAME is deliberately kept — it covers connection-pool clients and
//     application code that runs without a USE statement.
const SelectSlowQueryDigests = `
SELECT
	DIGEST,
	SCHEMA_NAME,
	QUERY_SAMPLE_TEXT,
	COUNT_STAR,
	SUM_TIMER_WAIT/1e9 as total_latency_ms,
	AVG_TIMER_WAIT/1e9 as avg_latency_ms,
	MAX_TIMER_WAIT/1e9 as max_latency_ms,
	CASE WHEN COUNT_STAR > 0 THEN SUM_ROWS_EXAMINED/COUNT_STAR ELSE 0 END as avg_rows_examined,
	CASE WHEN COUNT_STAR > 0 THEN SUM_ROWS_SENT/COUNT_STAR ELSE 0 END as avg_rows_sent,
	SUM_NO_INDEX_USED,
	SUM_NO_GOOD_INDEX_USED
FROM performance_schema.events_statements_summary_by_digest
WHERE COUNT_STAR > 0
  AND SUM_TIMER_WAIT >= 0
  AND AVG_TIMER_WAIT >= 0
  AND MAX_TIMER_WAIT >= 0
  AND SUM_TIMER_WAIT < 1000000000000000000
  AND AVG_TIMER_WAIT < 1000000000000000000
  AND MAX_TIMER_WAIT < 1000000000000000000
  AND COALESCE(DIGEST_TEXT, '') NOT REGEXP
      '^(START TRANSACTION|COMMIT|ROLLBACK|BEGIN|SAVEPOINT|RELEASE SAVEPOINT|SET TRANSACTION|XA )'
  AND COALESCE(SCHEMA_NAME, '') NOT IN
      ('mysql', 'information_schema', 'performance_schema', 'sys')
ORDER BY SUM_TIMER_WAIT DESC
LIMIT 100
`

// SelectQueryDigests fetches all digest-level cumulative counters from
// performance_schema including lock time and rows_affected (missing from the older
// SelectSlowQueryDigests). The query_analytics probe reads this every cycle and
// stores the DELTA vs the previous run as a bucket row. No LIMIT — all patterns
// must be captured so the advisor can reason about the full workload.
//
// The DIGEST=NULL overflow row is deliberately KEPT (DIGEST_TEXT is also NULL for
// it, so the TCL filter's COALESCE passes it through): once the server exceeds
// performance_schema_digests_size, all further distinct statements collapse into
// that single row, and dropping it would make the db/query tabs undercount the
// real workload by orders of magnitude. The probe folds it into a synthetic
// "(overflow)" key.
//
// TCL/SET is excluded to match SelectUserMetrics — transaction-control statements
// carry no query-load signal and are reported in the Transactions panel. This is
// the same exclusion proven in SelectSlowQueryDigests.
const SelectQueryDigests = `
SELECT
  DIGEST,
  SCHEMA_NAME,
  QUERY_SAMPLE_TEXT,
  COUNT_STAR,
  SUM_TIMER_WAIT/1e9    AS query_time_ms,
  AVG_TIMER_WAIT/1e9    AS query_time_avg,
  MAX_TIMER_WAIT/1e9    AS query_time_max,
  SUM_LOCK_TIME/1e9     AS lock_time_ms,
  SUM_ROWS_SENT         AS rows_sent,
  SUM_ROWS_EXAMINED     AS rows_examined,
  SUM_ROWS_AFFECTED     AS rows_affected,
  SUM_NO_INDEX_USED     AS no_index_used
FROM performance_schema.events_statements_summary_by_digest
WHERE COUNT_STAR > 0
  AND COALESCE(SCHEMA_NAME, '') NOT IN
      ('mysql', 'information_schema', 'performance_schema', 'sys')
  AND COALESCE(DIGEST_TEXT, '') NOT REGEXP
      '^(START TRANSACTION|COMMIT|ROLLBACK|BEGIN|SAVEPOINT|RELEASE SAVEPOINT|SET TRANSACTION|SET |XA )'
  AND COALESCE(DIGEST_TEXT, '') NOT REGEXP
      'performance_schema|information_schema'
ORDER BY SUM_TIMER_WAIT DESC
`

// SelectPreparedStatements is the second QAN ingestion source — it captures the
// application workload that SelectQueryDigests CANNOT see.
//
// Apps that use native (binary-protocol) prepared statements through a connection
// pooler (e.g. proxysql multiplexing) execute their real SELECT/INSERT/UPDATE/DELETE
// as COM_STMT_EXECUTE. MySQL assigns NO digest to those executes, so they never
// appear in events_statements_summary_by_digest — the digest tabs are blind to the
// app (only text-protocol clients like IDEs/admin/monitoring show up there).
//
// performance_schema.prepared_statements_instances is a SEPARATE instrumentation
// that DOES track every prepared statement with its SQL_TEXT and per-statement
// counters (executes, timers, rows, no-index). It has no schema column, so the
// schema is resolved by joining the owning thread to threads.PROCESSLIST_DB.
//
// The same statement appears once per backend connection that prepared it (the
// pooler keeps it prepared on each). OBJECT_INSTANCE_BEGIN uniquely identifies each
// such instance: the probe deltas per-instance (counters are cumulative since the
// instance was prepared) and only THEN aggregates rows sharing the same normalized
// SQL_TEXT, so connection churn cannot inflate the totals.
//
// Timers are in picoseconds; divided to milliseconds here to match SelectQueryDigests.
// System schemas and the connection-setup SET/TCL noise are excluded so this source
// ranks the same population as the digest tabs. Feature-detected by the caller: on
// servers without this table (older MariaDB) the query errors and the probe skips it.
const SelectPreparedStatements = `
SELECT
  p.OBJECT_INSTANCE_BEGIN           AS instance_id,
  t.PROCESSLIST_DB                  AS schema_name,
  p.SQL_TEXT                        AS sql_text,
  p.COUNT_EXECUTE                   AS exec_count,
  p.SUM_TIMER_EXECUTE/1e9           AS exec_time_ms,
  p.MAX_TIMER_EXECUTE/1e9           AS exec_time_max_ms,
  p.SUM_LOCK_TIME/1e9              AS lock_time_ms,
  p.SUM_ROWS_SENT                  AS rows_sent,
  p.SUM_ROWS_EXAMINED              AS rows_examined,
  p.SUM_ROWS_AFFECTED             AS rows_affected,
  p.SUM_NO_INDEX_USED             AS no_index_used
FROM performance_schema.prepared_statements_instances p
JOIN performance_schema.threads t ON t.THREAD_ID = p.OWNER_THREAD_ID
WHERE p.COUNT_EXECUTE > 0
  AND t.PROCESSLIST_DB IS NOT NULL
  AND t.PROCESSLIST_DB NOT IN ('mysql', 'information_schema', 'performance_schema', 'sys')
  AND COALESCE(p.SQL_TEXT, '') NOT REGEXP
      '^(START TRANSACTION|COMMIT|ROLLBACK|BEGIN|SAVEPOINT|RELEASE SAVEPOINT|SET TRANSACTION|SET |XA )'
`

// SelectUserMetrics fetches per-user aggregate counters from the dedicated
// performance_schema user summary table. Grouped by USER so each user appears
// once with totals.
//
// EVENT_NAME selection — must match the per-execution population the digest table
// (events_statements_summary_by_digest, used by the query/db tabs) counts, so the
// user tab and db tab reconcile:
//
//   - INCLUDE 'statement/sql/%'      — text-protocol statements.
//   - INCLUDE 'statement/com/Execute' — binary-protocol PREPARED-statement
//     executions. Apps using native prepared statements (Laravel/PDO, etc.) run
//     their SELECT/INSERT/UPDATE/DELETE here, NOT under statement/sql/*. Omitting
//     it loses the real data queries (and their rows_examined/rows_sent), leaving
//     only zero-row transaction-control statements — the cause of huge counts
//     with rows_examined≈0.
//   - EXCLUDE statement/com/Prepare  — the parse phase, not an execution.
//   - EXCLUDE statement/sp/%         — every inner stored-proc statement (fan-out).
//   - EXCLUDE TCL/SET (begin/commit/rollback/savepoint/set_option/xa_*) — these
//     are transaction-control churn with no query-load or tuning signal; they are
//     reported separately in the Transactions panel. Excluding them here keeps the
//     user load count comparable to the (also TCL-filtered) digest tabs.
//
// Note this table has no schema column, so system-schema activity cannot be
// excluded the way the digest query does.
const SelectUserMetrics = `
SELECT
  USER,
  SUM(COUNT_STAR)         AS query_count,
  SUM(SUM_TIMER_WAIT)/1e9 AS query_time_ms,
  SUM(SUM_LOCK_TIME)/1e9  AS lock_time_ms,
  SUM(SUM_ROWS_SENT)      AS rows_sent,
  SUM(SUM_ROWS_EXAMINED)  AS rows_examined,
  SUM(SUM_ROWS_AFFECTED)  AS rows_affected
FROM performance_schema.events_statements_summary_by_user_by_event_name
WHERE USER IS NOT NULL AND USER != ''
  AND (EVENT_NAME LIKE 'statement/sql/%' OR EVENT_NAME = 'statement/com/Execute')
  AND EVENT_NAME NOT IN (
    'statement/sql/begin','statement/sql/commit','statement/sql/rollback',
    'statement/sql/savepoint','statement/sql/release_savepoint',
    'statement/sql/rollback_to_savepoint','statement/sql/set_option',
    'statement/sql/xa_start','statement/sql/xa_commit','statement/sql/xa_rollback')
GROUP BY USER
ORDER BY query_time_ms DESC
`

// SelectUptime returns the server uptime in seconds — used to guard "unused index"
// advice so a recently-restarted server (with reset perf_schema counters) doesn't
// produce false "drop this index" recommendations. Returns (Variable_name, Value).
const SelectUptime = `SHOW GLOBAL STATUS WHERE Variable_name = 'Uptime'`

// BuildIndexUsage returns one query (and args) with per-index read/write counters
// from performance_schema joined to table size — used by the advisor to flag unused
// and write-only secondary indexes. PRIMARY and table-scan (NULL index) rows are
// excluded. An empty db means all user schemas.
func BuildIndexUsage(db string) (string, []interface{}) {
	q := `
SELECT i.OBJECT_SCHEMA, i.OBJECT_NAME, i.INDEX_NAME,
       i.COUNT_FETCH, i.COUNT_INSERT, i.COUNT_UPDATE, i.COUNT_DELETE, i.COUNT_STAR,
       t.DATA_LENGTH, t.INDEX_LENGTH
FROM performance_schema.table_io_waits_summary_by_index_usage i
JOIN information_schema.TABLES t
  ON t.TABLE_SCHEMA = i.OBJECT_SCHEMA AND t.TABLE_NAME = i.OBJECT_NAME
WHERE i.INDEX_NAME IS NOT NULL
  AND i.INDEX_NAME <> 'PRIMARY'
  AND i.OBJECT_SCHEMA NOT IN (` + systemSchemas + `)`
	var args []interface{}
	if db != "" {
		q += " AND i.OBJECT_SCHEMA = ?"
		args = append(args, db)
	}
	return q, args
}

// SelectRedundantIndexes lists indexes MySQL's own sys schema considers redundant
// (fully covered by a dominant index), including a ready-to-run DROP statement.
// Requires the sys schema (MySQL 5.7+/8.x); callers fall back on error.
const SelectRedundantIndexes = `
SELECT table_schema, table_name, redundant_index_name, redundant_index_columns,
       dominant_index_name, dominant_index_columns, sql_drop_index
FROM sys.schema_redundant_indexes
WHERE table_schema NOT IN (` + systemSchemas + `)`

// SelectIndexUsageAll returns per-index read/write counters for every secondary
// index across user schemas — used by the background collector to build usage
// history. PRIMARY and table-scan (NULL index) rows are excluded.
const SelectIndexUsageAll = `
SELECT OBJECT_SCHEMA, OBJECT_NAME, INDEX_NAME,
       COUNT_FETCH, COUNT_INSERT, COUNT_UPDATE, COUNT_DELETE
FROM performance_schema.table_io_waits_summary_by_index_usage
WHERE INDEX_NAME IS NOT NULL
  AND INDEX_NAME <> 'PRIMARY'
  AND OBJECT_SCHEMA NOT IN (` + systemSchemas + `)`

// SelectUserAccounts lists every account with the fields needed to flag insecure
// configurations: accounts reachable from any host and accounts with no password.
// authentication_string + plugin are present on MySQL 5.7+/8.x and MariaDB 10.x.
const SelectUserAccounts = `
SELECT User, Host, plugin, authentication_string
FROM mysql.user`

// SelectInnoDBLogVariables returns the redo-log sizing variables. Newer MySQL
// (8.0.30+) uses innodb_redo_log_capacity; older MySQL/MariaDB use the
// file-size × files-in-group product. Returns (Variable_name, Value).
const SelectInnoDBLogVariables = `
SHOW GLOBAL VARIABLES WHERE Variable_name IN
  ('innodb_log_file_size','innodb_log_files_in_group','innodb_redo_log_capacity')`

// SelectInnoDBLogWritten returns bytes written to the redo log since server start.
const SelectInnoDBLogWritten = `SHOW GLOBAL STATUS WHERE Variable_name = 'Innodb_os_log_written'`

// BuildWorkloadStats returns per-table read/write counters from performance_schema,
// used to classify a cluster as read- or write-heavy and find the hottest tables.
// An empty db means all user schemas.
func BuildWorkloadStats(db string) (string, []interface{}) {
	q := `
SELECT OBJECT_SCHEMA, OBJECT_NAME, COUNT_READ, COUNT_WRITE
FROM performance_schema.table_io_waits_summary_by_table
WHERE OBJECT_SCHEMA NOT IN (` + systemSchemas + `)
  AND COUNT_STAR > 0`
	var args []interface{}
	if db != "" {
		q += " AND OBJECT_SCHEMA = ?"
		args = append(args, db)
	}
	return q, args
}

// Replication delay configuration
func BuildChangeReplicationDelay57(seconds int) string {
	return fmt.Sprintf("CHANGE MASTER TO MASTER_DELAY = %d", seconds)
}

func BuildChangeReplicationDelay80(seconds int) string {
	return fmt.Sprintf("CHANGE REPLICATION SOURCE TO SOURCE_DELAY = %d", seconds)
}

// Replication channel control (with 5.7 fallback)
func StopReplicaChannel(channel string) string {
	if channel == "" {
		return "STOP REPLICA"
	}
	return fmt.Sprintf("STOP REPLICA FOR CHANNEL '%s'", escapeSQL(channel))
}

func StopReplicaChannelFallback(channel string) string {
	if channel == "" {
		return "STOP SLAVE"
	}
	return fmt.Sprintf("STOP SLAVE FOR CHANNEL '%s'", escapeSQL(channel))
}

func StartReplicaChannel(channel string) string {
	if channel == "" {
		return "START REPLICA"
	}
	return fmt.Sprintf("START REPLICA FOR CHANNEL '%s'", escapeSQL(channel))
}

func StartReplicaChannelFallback(channel string) string {
	if channel == "" {
		return "START SLAVE"
	}
	return fmt.Sprintf("START SLAVE FOR CHANNEL '%s'", escapeSQL(channel))
}

func ResetReplicaChannel(channel string) string {
	if channel == "" {
		return "RESET REPLICA ALL"
	}
	return fmt.Sprintf("RESET REPLICA ALL FOR CHANNEL '%s'", escapeSQL(channel))
}

func ResetReplicaChannelFallback(channel string) string {
	if channel == "" {
		return "RESET SLAVE ALL"
	}
	return fmt.Sprintf("RESET SLAVE ALL FOR CHANNEL '%s'", escapeSQL(channel))
}

// Helper: escape backtick-wrapped SQL identifier. Embedded backticks are doubled
// so an identifier containing a backtick cannot break out of the quoting.
func escapeSQLIdent(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}

// Helper: escape single quote in SQL strings (already defined in users/queries.go but repeated for consistency)
// In a real implementation, you'd import from a shared location
func escapeSQL(s string) string {
	result := ""
	for _, char := range s {
		if char == '\'' {
			result += "''"
		} else {
			result += string(char)
		}
	}
	return result
}
