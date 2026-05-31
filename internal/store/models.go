package store

import (
	"time"

	"github.com/google/uuid"
)

// CredBackend identifies how MySQL credentials are stored for a cluster.
type CredBackend string

const (
	CredBackendStore     CredBackend = "store"          // AES-256-GCM encrypted in PostgreSQL
	CredBackendVaultDB   CredBackend = "vault_db_engine" // Vault Database Secret Engine roles
)

// Cluster is the central config entity — topology + credential metadata.
// Passwords are never stored in plaintext; see CredBackend.
type Cluster struct {
	ID               uuid.UUID   `json:"id"`
	Name             string      `json:"name"`
	InstanceName     string      `json:"instance_name"`
	MySQLPort        int         `json:"mysql_port"`
	ReplicationUser  string      `json:"replication_user"`
	ManagementUser   string      `json:"management_user"`
	CredBackend      CredBackend `json:"cred_backend"`
	VaultDBReplRole  string      `json:"vault_db_repl_role,omitempty"`
	VaultDBMgmtRole  string      `json:"vault_db_mgmt_role,omitempty"`
	Nodes            []*Node     `json:"nodes,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
	UpdatedAt        time.Time   `json:"updated_at"`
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
	ID            int64     `json:"id"`
	ClusterName   string    `json:"cluster_name"`
	NodeHostname  string    `json:"node_hostname"`
	VariableName  string    `json:"variable_name"`
	OldValue      *string   `json:"old_value"`
	NewValue      string    `json:"new_value"`
	ChangedBy     string    `json:"changed_by"`
	ChangedAt     time.Time `json:"changed_at"`
}

// SlowQuerySnapshot represents a periodic snapshot of slow query digest data from performance_schema.
type SlowQuerySnapshot struct {
	ID              int64    `json:"id"`
	ClusterName     string   `json:"cluster_name"`
	NodeHostname    string   `json:"node_hostname"`
	SnapshotAt      time.Time `json:"snapshot_at"`
	Digest          string   `json:"digest"`
	SchemaName      *string  `json:"schema_name"`
	QuerySample     *string  `json:"query_sample"`
	ExecCount       *int64   `json:"exec_count"`
	TotalLatencyMs  *float64 `json:"total_latency_ms"`
	AvgLatencyMs    *float64 `json:"avg_latency_ms"`
	MaxLatencyMs    *float64 `json:"max_latency_ms"`
	AvgRowsExamined *float64 `json:"avg_rows_examined"`
	AvgRowsSent     *float64 `json:"avg_rows_sent"`
}
