package queries

// ShowGlobalStatusMetrics fetches the counters needed for dashboard KPIs.
// Works on MySQL 5.7+, MySQL 8.x, MariaDB 10.x+.
// Returns rows: (Variable_name, Value)
const ShowGlobalStatusMetrics = `
SHOW GLOBAL STATUS
WHERE Variable_name IN (
    'Uptime',
    'Threads_connected',
    'Threads_running',
    'Queries',
    'Questions',
    'Slow_queries',
    'Com_select',
    'Com_insert',
    'Com_update',
    'Com_delete',
    'Bytes_received',
    'Bytes_sent'
)`

// ShowInnoDBMetrics fetches InnoDB buffer-pool and row-operation counters used by
// the innodb_health probe. Works on MySQL 5.7+/8.x and MariaDB 10.x+.
// Returns rows: (Variable_name, Value)
const ShowInnoDBMetrics = `
SHOW GLOBAL STATUS
WHERE Variable_name IN (
    'Innodb_buffer_pool_pages_total',
    'Innodb_buffer_pool_pages_data',
    'Innodb_buffer_pool_pages_free',
    'Innodb_buffer_pool_read_requests',
    'Innodb_buffer_pool_reads',
    'Innodb_rows_read',
    'Innodb_rows_inserted',
    'Innodb_rows_updated',
    'Innodb_rows_deleted',
    'Innodb_deadlocks'
)`

// SelectLongRunningQueries returns connections whose current statement has been
// running longer than the given threshold (seconds), excluding idle/sleeping and
// system/daemon connections. The single placeholder is the threshold in seconds.
// Returns: (ID, USER, DB, COMMAND, TIME, STATE, INFO)
const SelectLongRunningQueries = `
SELECT ID, USER, COALESCE(DB, ''), COMMAND, TIME, COALESCE(STATE, ''), COALESCE(INFO, '')
FROM information_schema.PROCESSLIST
WHERE COMMAND NOT IN ('Sleep', 'Daemon', 'Binlog Dump', 'Binlog Dump GTID')
  AND INFO IS NOT NULL
  AND TIME >= ?
ORDER BY TIME DESC`

