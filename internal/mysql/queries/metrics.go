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
    'Questions',
    'Slow_queries',
    'Com_select',
    'Com_insert',
    'Com_update',
    'Com_delete',
    'Bytes_received',
    'Bytes_sent'
)`

