package queries

import (
	"fmt"
	"strings"
)

// Replication status queries — compatible with both MySQL 5.7 and 8.0.
// The 8.0+ syntax uses REPLICA; the 5.7 syntax uses SLAVE.
// callers use the Detect*() helpers to pick the right variant.

const (
	// ShowReplicaStatus is the MySQL 8.0+ command.
	ShowReplicaStatus = `SHOW REPLICA STATUS`

	// ShowSlaveStatus is the MySQL 5.7 / Percona compatible command.
	ShowSlaveStatus = `SHOW SLAVE STATUS`

	// ShowMasterStatus shows the binary log position on the current master.
	ShowMasterStatus = `SHOW MASTER STATUS`

	// ShowBinaryLogs lists all available binary log files.
	ShowBinaryLogs = `SHOW BINARY LOGS`

	// ShowGlobalVariables queries server variables.
	ShowGlobalVariables = `SHOW GLOBAL VARIABLES LIKE ?`

	// SelectVersion returns the MySQL server version string.
	SelectVersion = `SELECT @@version, @@version_comment`

	// SelectGTIDMode returns the current GTID enforcement mode.
	SelectGTIDMode = `SELECT @@gtid_mode`

	// SelectReadOnly returns whether the instance is in read-only mode.
	SelectReadOnly = `SELECT @@read_only, @@super_read_only`

	// StopReplica is the MySQL 8.0+ command.
	StopReplica = `STOP REPLICA`

	// StopSlave is the MySQL 5.7 compatible command.
	StopSlave = `STOP SLAVE`

	// StartReplica is the MySQL 8.0+ command.
	StartReplica = `START REPLICA`

	// StartSlave is the MySQL 5.7 compatible command.
	StartSlave = `START SLAVE`

	// ResetReplicaAll is used to clear replication config (MySQL 8.0+).
	ResetReplicaAll = `RESET REPLICA ALL`

	// ResetSlaveAll is the MySQL 5.7 compatible variant.
	ResetSlaveAll = `RESET SLAVE ALL`

	// SetReadOnly puts the instance into read-only mode.
	SetReadOnly = `SET GLOBAL read_only = ON`

	// SetReadWrite removes read-only restriction (for master promotion).
	SetReadWrite = `SET GLOBAL read_only = OFF`

	// SetSuperReadOnly enables super_read_only (blocks SUPER users too).
	SetSuperReadOnly = `SET GLOBAL super_read_only = ON`

	// SetSuperReadWrite disables super_read_only.
	SetSuperReadWrite = `SET GLOBAL super_read_only = OFF`

	// FlushTablesWithReadLock acquires a global read lock.
	FlushTablesWithReadLock = `FLUSH TABLES WITH READ LOCK`

	// UnlockTables releases any held locks.
	UnlockTables = `UNLOCK TABLES`

	// ShowProcessList returns active connections and queries.
	ShowProcessList = `SHOW PROCESSLIST`

	// WaitForReplication waits until the replica has applied all relay logs up to the given GTID.
	// Use with Sprintf to fill in the GTID set.
	WaitForReplicationFmt = `SELECT WAIT_FOR_EXECUTED_GTID_SET(%s, %d)`

	// GTIDSubtract computes the set of transactions present in the first GTID set
	// but absent from the second. Used for GTID gap analysis during emergency failover.
	// Bind params: (master_gtid, replica_gtid).
	GTIDSubtract = `SELECT GTID_SUBTRACT(?, ?)`
)

// ChangeReplicationSourceParams holds all parameters for a CHANGE REPLICATION SOURCE TO statement.
type ChangeReplicationSourceParams struct {
	SourceHost     string
	SourcePort     int
	SourceUser     string
	SourcePassword []byte // zeroed by caller after use
	AutoPosition   bool   // true = GTID-based (recommended); false = binlog position-based
	SourceLogFile  string // required when AutoPosition=false
	SourceLogPos   int64  // required when AutoPosition=false
}

// BuildChangeReplicationSource returns the SQL statement for changing the replication source.
// The password is embedded in the SQL string — treat the returned string as sensitive.
// The caller must zero SourcePassword after calling this function.
//
// MySQL 8.0+ syntax:
//
//	CHANGE REPLICATION SOURCE TO
//	  SOURCE_HOST='...', SOURCE_PORT=..., SOURCE_USER='...',
//	  SOURCE_PASSWORD='...', SOURCE_AUTO_POSITION=1
func BuildChangeReplicationSource(p ChangeReplicationSourceParams) string {
	if p.AutoPosition {
		return fmt.Sprintf(
			`CHANGE REPLICATION SOURCE TO `+
				`SOURCE_HOST=%q, `+
				`SOURCE_PORT=%d, `+
				`SOURCE_USER=%q, `+
				`SOURCE_PASSWORD=%q, `+
				`SOURCE_AUTO_POSITION=1`,
			p.SourceHost,
			p.SourcePort,
			p.SourceUser,
			string(p.SourcePassword),
		)
	}
	return fmt.Sprintf(
		`CHANGE REPLICATION SOURCE TO `+
			`SOURCE_HOST=%q, `+
			`SOURCE_PORT=%d, `+
			`SOURCE_USER=%q, `+
			`SOURCE_PASSWORD=%q, `+
			`SOURCE_LOG_FILE=%q, `+
			`SOURCE_LOG_POS=%d`,
		p.SourceHost,
		p.SourcePort,
		p.SourceUser,
		string(p.SourcePassword),
		p.SourceLogFile,
		p.SourceLogPos,
	)
}

// BuildChangeMasterTo returns the MySQL 5.7-compatible CHANGE MASTER TO SQL.
// Used as fallback when the server reports version < 8.0.
func BuildChangeMasterTo(p ChangeReplicationSourceParams) string {
	if p.AutoPosition {
		return fmt.Sprintf(
			`CHANGE MASTER TO `+
				`MASTER_HOST=%q, `+
				`MASTER_PORT=%d, `+
				`MASTER_USER=%q, `+
				`MASTER_PASSWORD=%q, `+
				`MASTER_AUTO_POSITION=1`,
			p.SourceHost,
			p.SourcePort,
			p.SourceUser,
			string(p.SourcePassword),
		)
	}
	return fmt.Sprintf(
		`CHANGE MASTER TO `+
			`MASTER_HOST=%q, `+
			`MASTER_PORT=%d, `+
			`MASTER_USER=%q, `+
			`MASTER_PASSWORD=%q, `+
			`MASTER_LOG_FILE=%q, `+
			`MASTER_LOG_POS=%d`,
		p.SourceHost,
		p.SourcePort,
		p.SourceUser,
		string(p.SourcePassword),
		p.SourceLogFile,
		p.SourceLogPos,
	)
}

// WaitForReplication returns the SQL to wait for GTID set execution.
func WaitForReplication(gtidSet string, timeoutSeconds int) string {
	// Single-quote the GTID literal so it is not parsed as an identifier under
	// sql_mode=ANSI_QUOTES; double any embedded single quote defensively.
	escaped := strings.ReplaceAll(gtidSet, "'", "''")
	return fmt.Sprintf(WaitForReplicationFmt, "'"+escaped+"'", timeoutSeconds)
}
