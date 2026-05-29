package inventory

// ClusterMap is the top-level structure returned by the loader.
// Key is the Ansible group name (e.g., "wallex_db", "blockchain_db").
type ClusterMap map[string]*Cluster

// Cluster represents a MySQL replication cluster as discovered from the Ansible inventory.
// It contains only topology and structural information — no credentials.
// Credentials (passwords) are resolved at runtime from environment variables.
type Cluster struct {
	// Name is the Ansible group name (e.g., "wallex_db").
	Name string `json:"name"`

	// InstanceName is the logical database instance name (mysql_instance_name var).
	InstanceName string `json:"instance_name"`

	// Nodes is the ordered list of cluster members.
	Nodes []*Node `json:"nodes"`

	// ReplicationUser is the MySQL username for replication (from config, not inventory).
	// Default: "infra-replication-user" (matches mysql_replication_user_username role default).
	ReplicationUser string `json:"replication_user"`

	// MySQLPort is the default MySQL TCP port for this cluster (0 = use global default).
	MySQLPort int `json:"mysql_port,omitempty"`

	// Databases is the list of database names declared in this cluster.
	Databases []string `json:"databases,omitempty"`
}

// Node represents a single MySQL host within a cluster.
type Node struct {
	// Hostname is the Ansible inventory hostname (e.g., "vm-at1-mariadb85021").
	Hostname string `json:"Hostname"`

	// Host is the resolved IP address (ansible_host).
	Host string `json:"Host"`

	// Port is the MySQL TCP port.
	Port int `json:"Port"`

	// SSHPort is the SSH port (ansible_port from all.yaml, typically 65422).
	SSHPort int `json:"SSHPort"`

	// ClusterName is the mysql_cluster_name host var value.
	ClusterName string `json:"ClusterName"`

	// ProxySQLReaderWeight is _proxysql_reader_weight.
	// Lower = preferred writer; first sorted node with weight 10 is the designated writer.
	ProxySQLReaderWeight int `json:"ProxySQLReaderWeight"`

	// IsBackupNode reflects _is_backup_node: exclude from master candidacy by default.
	IsBackupNode bool `json:"IsBackupNode"`

	// IsDataNode reflects _is_data_node: excluded from ProxySQL readers.
	IsDataNode bool `json:"IsDataNode"`
}

// NodeRole describes the inferred role of a node in the replication topology.
type NodeRole string

const (
	RoleMaster  NodeRole = "master"
	RoleReplica NodeRole = "replica"
	RoleUnknown NodeRole = "unknown"
)
