package queries

import "fmt"

// Variable queries
const (
	ShowAllGlobalVariables = "SHOW GLOBAL VARIABLES"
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

// Slow query performance_schema query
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
	CASE WHEN COUNT_STAR > 0 THEN SUM_ROWS_SENT/COUNT_STAR ELSE 0 END as avg_rows_sent
FROM performance_schema.events_statements_summary_by_digest
WHERE COUNT_STAR > 0
ORDER BY SUM_TIMER_WAIT DESC
LIMIT 100
`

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

// Helper: escape backtick-wrapped SQL identifier
func escapeSQLIdent(s string) string {
	return "`" + s + "`"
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
