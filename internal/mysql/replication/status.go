package replication

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/wallex/dbctl/internal/mysql/queries"
	mysqlclient "github.com/wallex/dbctl/internal/mysql"
)

// Status captures the parsed output of SHOW REPLICA STATUS / SHOW SLAVE STATUS.
// Fields mirror the MySQL column names but are typed.
type Status struct {
	// IsRunning is true when both IO and SQL threads are running.
	IsRunning bool

	// IORunning reflects Slave_IO_Running / Replica_IO_Running.
	IORunning string // "Yes", "No", "Connecting"

	// SQLRunning reflects Slave_SQL_Running / Replica_SQL_Running.
	SQLRunning string

	// SourceHost reflects Master_Host / Source_Host.
	SourceHost string

	// SourcePort reflects Master_Port / Source_Port.
	SourcePort int

	// SecondsBehindSource reflects Seconds_Behind_Master / Seconds_Behind_Source.
	// -1 means NULL (replica is not connected).
	SecondsBehindSource int64

	// ExecutedGTIDSet reflects Executed_Gtid_Set.
	ExecutedGTIDSet string

	// RetrievedGTIDSet reflects Retrieved_Gtid_Set.
	RetrievedGTIDSet string

	// MasterLogFile is the source binary log file the IO thread is reading.
	MasterLogFile string

	// ReadMasterLogPos is the byte offset in MasterLogFile.
	ReadMasterLogPos int64

	// RelayLogFile is the current relay log file.
	RelayLogFile string

	// ExecMasterLogPos is the byte position the SQL thread has applied up to.
	ExecMasterLogPos int64

	// LastIOErrno is the IO thread's last error code (0 = no error).
	LastIOErrno int

	// LastIOError is the IO thread's last error message.
	LastIOError string

	// LastSQLErrno is the SQL thread's last error code.
	LastSQLErrno int

	// LastSQLError is the SQL thread's last error message.
	LastSQLError string

	// GTIDCaughtUp is true when ExecutedGTIDSet == RetrievedGTIDSet (fully applied relay log).
	GTIDCaughtUp bool

	// AutoPosition reflects whether GTID auto-positioning is enabled.
	AutoPosition bool

	// ChannelName is the replication channel name (empty for default channel).
	ChannelName string
}

// IsHealthy returns true when both IO and SQL threads are running with no errors.
func (s *Status) IsHealthy() bool {
	return s.IORunning == "Yes" && s.SQLRunning == "Yes" &&
		s.LastIOErrno == 0 && s.LastSQLErrno == 0
}

// MasterStatus captures the parsed output of SHOW MASTER STATUS.
type MasterStatus struct {
	// File is the current binary log file name.
	File string

	// Position is the current binary log offset.
	Position int64

	// GTIDSet is the executed GTID set on this master.
	GTIDSet string

	// BinlogDoDB / BinlogIgnoreDB are the replication filters.
	BinlogDoDB     string
	BinlogIgnoreDB string
}

// NodeStatus combines the replica and master status for a single node,
// along with server metadata.
type NodeStatus struct {
	// Hostname is the inventory hostname.
	Hostname string

	// Host is the IP address.
	Host string

	// Reachable is true when we could connect to this node.
	Reachable bool

	// ReplicaStatus is nil when the node is not configured as a replica.
	ReplicaStatus *Status

	// MasterStatus is nil when binary logging is disabled.
	MasterStatus *MasterStatus

	// IsMaster is true when the node is NOT configured as a replica.
	IsMaster bool

	// ServerVersion is the MySQL version string.
	ServerVersion string

	// ReadOnly reflects @@read_only.
	ReadOnly bool

	// SuperReadOnly reflects @@super_read_only.
	SuperReadOnly bool

	// GTIDMode reflects @@gtid_mode value.
	GTIDMode string
}

// FetchNodeStatus collects complete replication status from a live NodeClient.
func FetchNodeStatus(ctx context.Context, client *mysqlclient.NodeClient, hostname, host string) (*NodeStatus, error) {
	ns := &NodeStatus{Hostname: hostname, Host: host}

	// Check basic connectivity
	if err := client.Ping(ctx); err != nil {
		ns.Reachable = false
		return ns, nil
	}
	ns.Reachable = true

	// Server version
	version, err := fetchVersion(ctx, client)
	if err == nil {
		ns.ServerVersion = version
	}

	// GTID mode
	gtidMode, err := fetchGTIDMode(ctx, client)
	if err == nil {
		ns.GTIDMode = gtidMode
	}

	// read_only / super_read_only
	ro, sro, err := fetchReadOnly(ctx, client)
	if err == nil {
		ns.ReadOnly = ro
		ns.SuperReadOnly = sro
	}

	// Replica status
	rs, err := fetchReplicaStatus(ctx, client)
	if err == nil && rs != nil {
		ns.ReplicaStatus = rs
		ns.IsMaster = false
	} else {
		ns.IsMaster = true
	}

	// Master / binary log status
	ms, err := fetchMasterStatus(ctx, client)
	if err == nil {
		ns.MasterStatus = ms
	}

	return ns, nil
}

// fetchVersion queries @@version.
func fetchVersion(ctx context.Context, c *mysqlclient.NodeClient) (string, error) {
	var version, comment string
	row := c.QueryRowContext(ctx, queries.SelectVersion)
	if err := row.Scan(&version, &comment); err != nil {
		return "", err
	}
	return version, nil
}

// fetchGTIDMode queries @@gtid_mode.
func fetchGTIDMode(ctx context.Context, c *mysqlclient.NodeClient) (string, error) {
	var mode string
	row := c.QueryRowContext(ctx, queries.SelectGTIDMode)
	if err := row.Scan(&mode); err != nil {
		return "", err
	}
	return mode, nil
}

// fetchReadOnly queries @@read_only and @@super_read_only.
func fetchReadOnly(ctx context.Context, c *mysqlclient.NodeClient) (bool, bool, error) {
	var ro, sro int
	row := c.QueryRowContext(ctx, queries.SelectReadOnly)
	if err := row.Scan(&ro, &sro); err != nil {
		return false, false, err
	}
	return ro == 1, sro == 1, nil
}

// fetchReplicaStatus runs SHOW REPLICA STATUS (with 5.7 fallback) and returns
// the parsed status. Returns (nil, nil) when the node is not a replica.
func fetchReplicaStatus(ctx context.Context, c *mysqlclient.NodeClient) (*Status, error) {
	rows, err := c.QueryContext(ctx, queries.ShowReplicaStatus)
	if err != nil {
		// 5.7 fallback
		rows, err = c.QueryContext(ctx, queries.ShowSlaveStatus)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	if !rows.Next() {
		// No rows = node is not configured as a replica.
		return nil, nil
	}

	return scanReplicaStatus(rows)
}

// scanReplicaStatus scans a SHOW REPLICA STATUS row into a Status struct.
// The column set varies between MySQL 5.7 and 8.0, so we use column-name lookup.
func scanReplicaStatus(rows *sql.Rows) (*Status, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	// Build a slice of interface{} scanners, one per column.
	vals := make([]interface{}, len(cols))
	ptrs := make([]interface{}, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, fmt.Errorf("scanning replica status: %w", err)
	}

	// Map column names to their index for easy lookup.
	colIdx := make(map[string]int, len(cols))
	for i, c := range cols {
		colIdx[strings.ToLower(c)] = i
	}

	get := func(name string) interface{} {
		if i, ok := colIdx[strings.ToLower(name)]; ok {
			return vals[i]
		}
		return nil
	}
	getString := func(name string) string {
		v := get(name)
		if v == nil {
			return ""
		}
		switch s := v.(type) {
		case string:
			return s
		case []byte:
			return string(s)
		}
		return fmt.Sprintf("%v", v)
	}
	getInt64 := func(name string) int64 {
		v := get(name)
		if v == nil {
			return -1
		}
		switch n := v.(type) {
		case int64:
			return n
		case uint64:
			return int64(n)
		case []byte:
			var i int64
			fmt.Sscanf(string(n), "%d", &i)
			return i
		}
		return -1
	}
	getInt := func(name string) int {
		return int(getInt64(name))
	}

	// Support both old (Master_*) and new (Source_*) column names.
	ioRunning := getString("Replica_IO_Running")
	if ioRunning == "" {
		ioRunning = getString("Slave_IO_Running")
	}
	sqlRunning := getString("Replica_SQL_Running")
	if sqlRunning == "" {
		sqlRunning = getString("Slave_SQL_Running")
	}
	sourceHost := getString("Source_Host")
	if sourceHost == "" {
		sourceHost = getString("Master_Host")
	}
	sourcePort := getInt("Source_Port")
	if sourcePort == 0 {
		sourcePort = getInt("Master_Port")
	}
	secondsBehind := getInt64("Seconds_Behind_Source")
	if secondsBehind == -1 {
		secondsBehind = getInt64("Seconds_Behind_Master")
	}
	masterLogFile := getString("Source_Log_File")
	if masterLogFile == "" {
		masterLogFile = getString("Master_Log_File")
	}
	readLogPos := getInt64("Read_Source_Log_Pos")
	if readLogPos == -1 {
		readLogPos = getInt64("Read_Master_Log_Pos")
	}
	execLogPos := getInt64("Exec_Source_Log_Pos")
	if execLogPos == -1 {
		execLogPos = getInt64("Exec_Master_Log_Pos")
	}
	autoPos := getInt("Auto_Position") == 1

	executedGTID := getString("Executed_Gtid_Set")
	retrievedGTID := getString("Retrieved_Gtid_Set")
	gtidCaughtUp := executedGTID != "" && executedGTID == retrievedGTID

	s := &Status{
		IORunning:            ioRunning,
		SQLRunning:           sqlRunning,
		IsRunning:            ioRunning == "Yes" && sqlRunning == "Yes",
		SourceHost:           sourceHost,
		SourcePort:           sourcePort,
		SecondsBehindSource:  secondsBehind,
		ExecutedGTIDSet:      executedGTID,
		RetrievedGTIDSet:     retrievedGTID,
		GTIDCaughtUp:         gtidCaughtUp,
		MasterLogFile:        masterLogFile,
		ReadMasterLogPos:     readLogPos,
		RelayLogFile:         getString("Relay_Log_File"),
		ExecMasterLogPos:     execLogPos,
		LastIOErrno:          getInt("Last_IO_Errno"),
		LastIOError:          getString("Last_IO_Error"),
		LastSQLErrno:         getInt("Last_SQL_Errno"),
		LastSQLError:         getString("Last_SQL_Error"),
		AutoPosition:         autoPos,
		ChannelName:          getString("Channel_Name"),
	}
	return s, nil
}

// fetchMasterStatus runs SHOW MASTER STATUS and returns the parsed result.
func fetchMasterStatus(ctx context.Context, c *mysqlclient.NodeClient) (*MasterStatus, error) {
	rows, err := c.QueryContext(ctx, queries.ShowMasterStatus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, nil
	}

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	vals := make([]interface{}, len(cols))
	ptrs := make([]interface{}, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, err
	}
	colIdx := make(map[string]int, len(cols))
	for i, c := range cols {
		colIdx[strings.ToLower(c)] = i
	}
	str := func(name string) string {
		i, ok := colIdx[strings.ToLower(name)]
		if !ok {
			return ""
		}
		switch s := vals[i].(type) {
		case string:
			return s
		case []byte:
			return string(s)
		}
		return ""
	}
	i64 := func(name string) int64 {
		i, ok := colIdx[strings.ToLower(name)]
		if !ok {
			return 0
		}
		switch n := vals[i].(type) {
		case int64:
			return n
		case uint64:
			return int64(n)
		}
		return 0
	}

	return &MasterStatus{
		File:           str("File"),
		Position:       i64("Position"),
		GTIDSet:        str("Executed_Gtid_Set"),
		BinlogDoDB:     str("Binlog_Do_DB"),
		BinlogIgnoreDB: str("Binlog_Ignore_DB"),
	}, nil
}
