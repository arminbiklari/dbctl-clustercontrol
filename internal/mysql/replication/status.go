package replication

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	mysqlclient "gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql"
	"gitlab.ecoex.ir/a.biklari/dbctl/internal/mysql/queries"
)

// Status holds the parsed output of SHOW REPLICA STATUS / SHOW SLAVE STATUS.
type Status struct {
	IsRunning           bool   `json:"IsRunning"`
	IORunning           string `json:"IORunning"`  // "Yes" | "No" | "Connecting"
	SQLRunning          string `json:"SQLRunning"` // "Yes" | "No"
	SourceHost          string `json:"SourceHost"`
	SourcePort          int    `json:"SourcePort"`
	SecondsBehindSource int64  `json:"SecondsBehindSource"` // -1 = NULL (not connected)
	ExecutedGTIDSet     string `json:"ExecutedGTIDSet"`
	RetrievedGTIDSet    string `json:"RetrievedGTIDSet"`
	GTIDCaughtUp        bool   `json:"GTIDCaughtUp"`
	AutoPosition        bool   `json:"AutoPosition"`
	MasterLogFile       string `json:"MasterLogFile"`
	ReadMasterLogPos    int64  `json:"ReadMasterLogPos"`
	RelayLogFile        string `json:"RelayLogFile"`
	ExecMasterLogPos    int64  `json:"ExecMasterLogPos"`
	LastIOErrno         int    `json:"LastIOErrno"`
	LastIOError         string `json:"LastIOError"`
	LastSQLErrno        int    `json:"LastSQLErrno"`
	LastSQLError        string `json:"LastSQLError"`
	ChannelName         string `json:"ChannelName"`
}

// IsHealthy returns true when both IO and SQL threads are running with no errors.
func (s *Status) IsHealthy() bool {
	return s.IORunning == "Yes" && s.SQLRunning == "Yes" &&
		s.LastIOErrno == 0 && s.LastSQLErrno == 0
}

// MasterStatus holds the parsed output of SHOW MASTER STATUS.
type MasterStatus struct {
	File           string `json:"File"`
	Position       int64  `json:"Position"`
	GTIDSet        string `json:"GTIDSet"`
	BinlogDoDB     string `json:"BinlogDoDB"`
	BinlogIgnoreDB string `json:"BinlogIgnoreDB"`
}

// NodeStatus holds the complete status for a single MySQL node.
// Role is determined solely from SHOW REPLICA STATUS:
//   - "master"  — query succeeded and returned zero rows (no replication configured)
//   - "replica" — query succeeded and returned one row
//   - "unknown" — query failed (permission denied, timeout, or other error)
type NodeStatus struct {
	Hostname string `json:"Hostname"`
	Host     string `json:"Host"`

	// Reachable is false when we cannot TCP-connect or authenticate.
	Reachable bool `json:"Reachable"`

	// Role: "master" | "replica" | "unknown"
	Role string `json:"Role"`

	// IsMaster is true only when Role == "master" (zero rows from SHOW REPLICA STATUS).
	IsMaster bool `json:"IsMaster"`

	// ReplicaStatus is nil for master nodes.
	ReplicaStatus *Status `json:"ReplicaStatus"`

	// MasterStatus is populated from SHOW MASTER STATUS (available on all nodes
	// with binary logging enabled, both master and replica).
	MasterStatus *MasterStatus `json:"MasterStatus"`

	// ServerVersion from SELECT VERSION().
	ServerVersion string `json:"ServerVersion"`

	// Errors collects non-fatal per-query error messages.
	Errors []string `json:"Errors,omitempty"`
}

func (ns *NodeStatus) addError(label string, err error) {
	if err != nil {
		ns.Errors = append(ns.Errors, label+": "+err.Error())
	}
}

// FetchNodeStatus collects replication status from a live NodeClient.
// It runs only the two queries needed for role detection:
//   - SHOW REPLICA STATUS (or SHOW SLAVE STATUS as 5.7 fallback)
//   - SHOW MASTER STATUS
//
// Additional optional queries (VERSION, GTID mode, read_only) are attempted but
// their failure does NOT affect role detection.
func FetchNodeStatus(ctx context.Context, client *mysqlclient.NodeClient, hostname, host string) (*NodeStatus, error) {
	ns := &NodeStatus{Hostname: hostname, Host: host, Role: "unknown"}

	// Connectivity check
	if err := client.Ping(ctx); err != nil {
		ns.Reachable = false
		return ns, nil
	}
	ns.Reachable = true

	// ── SHOW REPLICA STATUS — primary role detection ───────────────────────────
	replicaStatus, replicaErr := fetchReplicaStatus(ctx, client)
	switch {
	case replicaErr == nil && replicaStatus != nil:
		// Got a row → this node IS a replica.
		ns.ReplicaStatus = replicaStatus
		ns.Role = "replica"
		ns.IsMaster = false
	case replicaErr == nil && replicaStatus == nil:
		// Zero rows, no error → this node is a master (no replication configured).
		ns.Role = "master"
		ns.IsMaster = true
	default:
		// Query error → role unknown; do NOT assume master.
		ns.addError("SHOW REPLICA STATUS", replicaErr)
		ns.Role = "unknown"
		ns.IsMaster = false
	}

	// ── SHOW MASTER STATUS — binlog position (available on all nodes) ──────────
	if ms, err := fetchMasterStatus(ctx, client); err == nil {
		ns.MasterStatus = ms
	} else {
		ns.addError("SHOW MASTER STATUS", err)
	}

	// ── SELECT VERSION() — supplemental, failure is non-fatal ─────────────────
	if ver, err := fetchVersion(ctx, client); err == nil {
		ns.ServerVersion = ver
	}

	return ns, nil
}

// ── internal query functions ──────────────────────────────────────────────────

// fetchReplicaStatus runs SHOW REPLICA STATUS with SHOW SLAVE STATUS fallback.
// Returns (nil, nil) when the node is not a replica (zero rows, no error).
func fetchReplicaStatus(ctx context.Context, c *mysqlclient.NodeClient) (*Status, error) {
	rows, err := c.QueryContext(ctx, queries.ShowReplicaStatus)
	if err != nil {
		// MySQL 5.7 / Percona fallback
		rows, err = c.QueryContext(ctx, queries.ShowSlaveStatus)
		if err != nil {
			return nil, fmt.Errorf("SHOW REPLICA STATUS and SHOW SLAVE STATUS both failed: %w", err)
		}
	}
	defer rows.Close()

	if !rows.Next() {
		// Zero rows = not a replica.
		return nil, rows.Err()
	}
	return scanReplicaStatus(rows)
}

// fetchMasterStatus runs SHOW MASTER STATUS.
func fetchMasterStatus(ctx context.Context, c *mysqlclient.NodeClient) (*MasterStatus, error) {
	rows, err := c.QueryContext(ctx, queries.ShowMasterStatus)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err()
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
	colIdx := colMap(cols)
	str := func(name string) string { return colStr(vals, colIdx, name) }
	i64 := func(name string) int64 { return colI64(vals, colIdx, name) }

	return &MasterStatus{
		File:           str("File"),
		Position:       i64("Position"),
		GTIDSet:        str("Executed_Gtid_Set"),
		BinlogDoDB:     str("Binlog_Do_DB"),
		BinlogIgnoreDB: str("Binlog_Ignore_DB"),
	}, nil
}

// fetchVersion runs SELECT VERSION() — works for any MySQL user.
func fetchVersion(ctx context.Context, c *mysqlclient.NodeClient) (string, error) {
	var v string
	row := c.QueryRowContext(ctx, "SELECT VERSION()")
	return v, row.Scan(&v)
}

// ── SHOW REPLICA STATUS row scanner ──────────────────────────────────────────

func scanReplicaStatus(rows *sql.Rows) (*Status, error) {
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
		return nil, fmt.Errorf("scanning replica status: %w", err)
	}

	idx := colMap(cols)
	str := func(name string) string { return colStr(vals, idx, name) }
	i64 := func(name string) int64 { return colI64(vals, idx, name) }
	i := func(name string) int { return int(i64(name)) }

	// Support both 5.7 (Master_*) and 8.0 (Source_*) column names.
	ioRunning := first(str("Replica_IO_Running"), str("Slave_IO_Running"))
	sqlRunning := first(str("Replica_SQL_Running"), str("Slave_SQL_Running"))
	sourceHost := first(str("Source_Host"), str("Master_Host"))
	sourcePort := firstInt(i("Source_Port"), i("Master_Port"))
	lag := firstI64(i64("Seconds_Behind_Source"), i64("Seconds_Behind_Master"))
	masterLogFile := first(str("Source_Log_File"), str("Master_Log_File"))
	readLogPos := firstI64(i64("Read_Source_Log_Pos"), i64("Read_Master_Log_Pos"))
	execLogPos := firstI64(i64("Exec_Source_Log_Pos"), i64("Exec_Master_Log_Pos"))

	executed := str("Executed_Gtid_Set")
	retrieved := str("Retrieved_Gtid_Set")

	return &Status{
		IORunning:           ioRunning,
		SQLRunning:          sqlRunning,
		IsRunning:           ioRunning == "Yes" && sqlRunning == "Yes",
		SourceHost:          sourceHost,
		SourcePort:          sourcePort,
		SecondsBehindSource: lag,
		ExecutedGTIDSet:     executed,
		RetrievedGTIDSet:    retrieved,
		GTIDCaughtUp:        executed != "" && executed == retrieved,
		AutoPosition:        i("Auto_Position") == 1,
		MasterLogFile:       masterLogFile,
		ReadMasterLogPos:    readLogPos,
		RelayLogFile:        str("Relay_Log_File"),
		ExecMasterLogPos:    execLogPos,
		LastIOErrno:         i("Last_IO_Errno"),
		LastIOError:         str("Last_IO_Error"),
		LastSQLErrno:        i("Last_SQL_Errno"),
		LastSQLError:        str("Last_SQL_Error"),
		ChannelName:         str("Channel_Name"),
	}, nil
}

// ── column lookup helpers ─────────────────────────────────────────────────────

func colMap(cols []string) map[string]int {
	m := make(map[string]int, len(cols))
	for i, c := range cols {
		m[strings.ToLower(c)] = i
	}
	return m
}

func colStr(vals []interface{}, idx map[string]int, name string) string {
	i, ok := idx[strings.ToLower(name)]
	if !ok || vals[i] == nil {
		return ""
	}
	switch v := vals[i].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	return fmt.Sprintf("%v", vals[i])
}

func colI64(vals []interface{}, idx map[string]int, name string) int64 {
	i, ok := idx[strings.ToLower(name)]
	if !ok || vals[i] == nil {
		return -1
	}
	switch v := vals[i].(type) {
	case int64:
		return v
	case uint64:
		if v > uint64(1<<63-1) {
			return -1
		}
		return int64(v)
	case []byte:
		var n int64
		fmt.Sscanf(string(v), "%d", &n)
		return n
	case string:
		var n int64
		fmt.Sscanf(v, "%d", &n)
		return n
	}
	return -1
}

// first returns the first non-empty string from the candidates.
func first(candidates ...string) string {
	for _, s := range candidates {
		if s != "" {
			return s
		}
	}
	return ""
}

func firstInt(candidates ...int) int {
	for _, n := range candidates {
		if n != 0 {
			return n
		}
	}
	return 0
}

func firstI64(candidates ...int64) int64 {
	for _, n := range candidates {
		if n >= 0 {
			return n
		}
	}
	return -1
}
