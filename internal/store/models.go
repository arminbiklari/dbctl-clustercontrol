package store

import (
	"time"

	"github.com/google/uuid"
)

// CredBackend identifies how MySQL credentials are stored for a cluster.
type CredBackend string

const (
	CredBackendStore   CredBackend = "store"           // AES-256-GCM encrypted in PostgreSQL
	CredBackendVaultDB CredBackend = "vault_db_engine" // Vault Database Secret Engine roles
)

// Cluster is the central config entity — topology + credential metadata.
// Passwords are never stored in plaintext; see CredBackend.
type Cluster struct {
	ID              uuid.UUID   `json:"id"`
	Name            string      `json:"name"`
	InstanceName    string      `json:"instance_name"`
	MySQLPort       int         `json:"mysql_port"`
	ReplicationUser string      `json:"replication_user"`
	ManagementUser  string      `json:"management_user"`
	CredBackend     CredBackend `json:"cred_backend"`
	VaultDBReplRole string      `json:"vault_db_repl_role,omitempty"`
	VaultDBMgmtRole string      `json:"vault_db_mgmt_role,omitempty"`
	Nodes           []*Node     `json:"nodes,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// Node is a single MySQL host within a cluster.
type Node struct {
	ID                   uuid.UUID `json:"id"`
	ClusterID            uuid.UUID `json:"cluster_id"`
	Hostname             string    `json:"hostname"`
	Host                 string    `json:"host"`
	Port                 int       `json:"port"`
	SSHPort              int       `json:"ssh_port"`
	ProxySQLReaderWeight int       `json:"proxysql_reader_weight"`
	IsBackupNode         bool      `json:"is_backup_node"`
	IsDataNode           bool      `json:"is_data_node"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// ClusterSummary is the lightweight form used in list responses.
type ClusterSummary struct {
	ID              uuid.UUID   `json:"id"`
	Name            string      `json:"name"`
	InstanceName    string      `json:"instance_name"`
	NodeCount       int         `json:"node_count"`
	ReplicationUser string      `json:"replication_user"`
	CredBackend     CredBackend `json:"cred_backend"`
	CreatedAt       time.Time   `json:"created_at"`
}

// CreateClusterInput holds fields required to create a cluster.
type CreateClusterInput struct {
	Name            string
	InstanceName    string
	MySQLPort       int
	ReplicationUser string
	ManagementUser  string
	CredBackend     CredBackend
	VaultDBReplRole string
	VaultDBMgmtRole string
}

// UpdateClusterInput holds updatable cluster fields; zero values are ignored.
type UpdateClusterInput struct {
	InstanceName    *string
	MySQLPort       *int
	ReplicationUser *string
	ManagementUser  *string
	CredBackend     *CredBackend
	VaultDBReplRole *string
	VaultDBMgmtRole *string
}

// NodeInput holds fields for creating or updating a node.
type NodeInput struct {
	Hostname             string
	Host                 string
	Port                 int
	SSHPort              int
	ProxySQLReaderWeight int
	IsBackupNode         bool
	IsDataNode           bool
}

// VariableChange represents a single SET GLOBAL operation audit trail entry.
type VariableChange struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	VariableName string    `json:"variable_name"`
	OldValue     *string   `json:"old_value"`
	NewValue     string    `json:"new_value"`
	ChangedBy    string    `json:"changed_by"`
	ChangedAt    time.Time `json:"changed_at"`
}

// TableStatSnapshot is a point-in-time capture of a single table's size/row
// metrics, used for growth-trend analysis and the performance advisor.
type TableStatSnapshot struct {
	ID            int64     `json:"id"`
	ClusterName   string    `json:"cluster_name"`
	NodeHostname  string    `json:"node_hostname"`
	SchemaName    string    `json:"schema_name"`
	TableName     string    `json:"table_name"`
	CapturedAt    time.Time `json:"captured_at"`
	Engine        *string   `json:"engine"`
	RowCount      *int64    `json:"row_count"`
	AvgRowLength  *int64    `json:"avg_row_length"`
	DataLength    *int64    `json:"data_length"`
	IndexLength   *int64    `json:"index_length"`
	DataFree      *int64    `json:"data_free"`
	AutoIncrement *int64    `json:"auto_increment"`
}

// SlowQuerySnapshot represents a periodic snapshot of slow query digest data from performance_schema.
type SlowQuerySnapshot struct {
	ID              int64     `json:"id"`
	ClusterName     string    `json:"cluster_name"`
	NodeHostname    string    `json:"node_hostname"`
	SnapshotAt      time.Time `json:"snapshot_at"`
	Digest          string    `json:"digest"`
	SchemaName      *string   `json:"schema_name"`
	QuerySample     *string   `json:"query_sample"`
	ExecCount       *int64    `json:"exec_count"`
	TotalLatencyMs  *float64  `json:"total_latency_ms"`
	AvgLatencyMs    *float64  `json:"avg_latency_ms"`
	MaxLatencyMs    *float64  `json:"max_latency_ms"`
	AvgRowsExamined *float64  `json:"avg_rows_examined"`
	AvgRowsSent     *float64  `json:"avg_rows_sent"`
	// "Missing index" signals recorded by performance_schema (nullable on older snapshots).
	SumNoIndexUsed     *int64 `json:"sum_no_index_used"`
	SumNoGoodIndexUsed *int64 `json:"sum_no_good_index_used"`
}

// IndexUsageSnapshot is a point-in-time capture of a single index's read/write
// counters from performance_schema.table_io_waits_summary_by_index_usage, used to
// detect unused and write-only indexes over time.
type IndexUsageSnapshot struct {
	ID           int64     `json:"id"`
	ClusterName  string    `json:"cluster_name"`
	NodeHostname string    `json:"node_hostname"`
	SchemaName   string    `json:"schema_name"`
	TableName    string    `json:"table_name"`
	IndexName    string    `json:"index_name"`
	CapturedAt   time.Time `json:"captured_at"`
	RowsRead     *int64    `json:"rows_read"`
	RowsInserted *int64    `json:"rows_inserted"`
	RowsUpdated  *int64    `json:"rows_updated"`
	RowsDeleted  *int64    `json:"rows_deleted"`
}

// NodeStatusSample is a point-in-time capture of a node's replication/role status,
// produced by the cluster_poll scheduler probe so the UI can render cluster status
// from PostgreSQL instead of querying MySQL live.
type NodeStatusSample struct {
	ClusterName   string    `json:"cluster_name"`
	NodeHostname  string    `json:"node_hostname"`
	CapturedAt    time.Time `json:"captured_at"`
	Reachable     bool      `json:"reachable"`
	Role          *string   `json:"role"`
	IsMaster      bool      `json:"is_master"`
	ServerVersion *string   `json:"server_version"`
	SecondsBehind *int64    `json:"seconds_behind"` // nil for masters; -1 = not connected
	IORunning     *string   `json:"io_running"`
	SQLRunning    *string   `json:"sql_running"`
	GTIDExecuted  *string   `json:"gtid_executed"`
	ConnectError  *string   `json:"connect_error"`
}

// MetricsSample is a point-in-time capture of a node's SHOW GLOBAL STATUS counters,
// produced by the cluster_poll scheduler probe.
type MetricsSample struct {
	ClusterName      string    `json:"cluster_name"`
	NodeHostname     string    `json:"node_hostname"`
	CapturedAt       time.Time `json:"captured_at"`
	Uptime           *int64    `json:"uptime"`
	ThreadsConnected *int64    `json:"threads_connected"`
	ThreadsRunning   *int64    `json:"threads_running"`
	Questions        *int64    `json:"questions"`
	SlowQueries      *int64    `json:"slow_queries"`
	QPS              *float64  `json:"qps"`
}

// ScheduledRun is one execution of a recurring scheduler probe, surfaced in the
// Jobs UI alongside one-shot jobs.
type ScheduledRun struct {
	ID           int64      `json:"id"`
	ProbeKey     string     `json:"probe_key"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Status       string     `json:"status"`
	ClustersSeen int        `json:"clusters_seen"`
	NodesSeen    int        `json:"nodes_seen"`
	RowsWritten  int64      `json:"rows_written"`
	ErrorMsg     *string    `json:"error_msg"`
}

// AppSettings holds application-level configuration (single row). The PMM
// password is never included here in plaintext when crossing the API boundary.
type AppSettings struct {
	PMMEnabled       bool   `json:"pmm_enabled"`
	PMMAddress       string `json:"pmm_address"`
	PMMUsername      string `json:"pmm_username"`
	PMMPasswordEnc   []byte `json:"-"`
	PMMTLSSkipVerify bool   `json:"pmm_tls_skip_verify"`
	// PMMAnalyzerEnabled turns on PMM-sourced enrichment of advisor findings.
	PMMAnalyzerEnabled bool `json:"pmm_analyzer_enabled"`
	// PMMLookbackDays is the window (in days) the analyzer aggregates PMM metrics over.
	PMMLookbackDays int `json:"pmm_lookback_days"`
	// AnalyzerDisabled lists advisor analyzer keys (== recommendation categories) the
	// operator has switched off, so individual checks can be decoupled and silenced.
	AnalyzerDisabled []string `json:"analyzer_disabled"`
}

// IsAnalyzerDisabled reports whether the named advisor analyzer has been switched off.
func (s *AppSettings) IsAnalyzerDisabled(key string) bool {
	for _, k := range s.AnalyzerDisabled {
		if k == key {
			return true
		}
	}
	return false
}

// LookbackDays returns the configured analyzer window clamped to a sane range,
// defaulting to 7 days when unset.
func (s *AppSettings) LookbackDays() int {
	switch {
	case s.PMMLookbackDays <= 0:
		return 7
	case s.PMMLookbackDays > 90:
		return 90
	default:
		return s.PMMLookbackDays
	}
}
